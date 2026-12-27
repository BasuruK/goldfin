/**
 * The upload queue: each file is its own request.
 */

import { ApiError, messageFor } from '../request-core.ts';

const MAX_UPLOADS_IN_FLIGHT = 3;
// Mirrors the server's MaxDocumentBytes. It can close the connection before its refusal arrives.
const MAX_DOCUMENT_BYTES = 30_000_000;

const MAY_BE_SAVED =
  'It may still have been saved: check the Documents list before retrying, as a retry can add a second copy.';

type UploadStatus =
  { state: 'waiting' | 'uploading' | 'saved' } | { state: 'refused' | 'failed'; reason: string };

export type Upload = { key: number; file: File } & UploadStatus;

/** Only a refusal proves the server holds nothing; any other failure may have come after the save. */
export function mayHaveSaved(error: unknown): boolean {
  return !(error instanceof ApiError && error.kind === 'rejected');
}

function failureStatus(error: unknown): UploadStatus {
  const message = messageFor(error, 'Could not upload the Document.');
  if (!mayHaveSaved(error)) return { state: 'refused', reason: message };
  // The shared timeout message says "Try again", which would add a second copy of a saved Document.
  const timedOut = error instanceof ApiError && error.kind === 'timeout';
  const cause = timedOut ? 'The upload timed out.' : message;
  return { state: 'failed', reason: `${cause} ${MAY_BE_SAVED}` };
}

export function createUploadQueue(
  send: (file: File) => Promise<unknown>,
  onChange: (uploads: readonly Upload[]) => void
) {
  let uploads: Upload[] = [];
  let stopped = false;

  function set(key: number, status: UploadStatus): void {
    uploads = uploads.map((upload) =>
      upload.key === key ? { key, file: upload.file, ...status } : upload
    );
  }

  function pump(): void {
    if (stopped) return;
    const free = MAX_UPLOADS_IN_FLIGHT - uploads.filter((u) => u.state === 'uploading').length;
    for (const upload of uploads.filter((u) => u.state === 'waiting').slice(0, free)) {
      set(upload.key, { state: 'uploading' });
      void run(upload);
    }
    onChange(uploads);
  }

  // Async, so a refusal here settles after pump has finished starting files, as a server's does.
  async function upload(file: File): Promise<void> {
    if (file.size > MAX_DOCUMENT_BYTES) {
      throw new ApiError('rejected', 'The Document is over 30 MB.');
    }
    await send(file);
  }

  async function run({ key, file }: Upload): Promise<void> {
    try {
      await upload(file);
      set(key, { state: 'saved' });
    } catch (error) {
      set(key, failureStatus(error));
    }
    pump();
  }

  return {
    add(files: Iterable<File>): void {
      for (const file of files) {
        uploads = [...uploads, { key: uploads.length, file, state: 'waiting' }];
      }
      pump();
    },
    retry(key: number): void {
      const state = uploads.find((upload) => upload.key === key)?.state;
      // A second click arrives after the first moved the file on, so it cannot upload twice.
      if (state !== 'refused' && state !== 'failed') return;
      set(key, { state: 'waiting' });
      pump();
    },
    /** Drops what is still waiting. A request already in flight finishes, and may be saved. */
    stop(): void {
      stopped = true;
    }
  };
}
