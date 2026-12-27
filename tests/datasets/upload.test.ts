import assert from 'node:assert/strict';
import { test } from 'node:test';

import { createUploadQueue, type Upload } from '../../src/lib/datasets/upload.ts';
import { ApiError } from '../../src/lib/request-core.ts';

/** A queue whose sends stay open until the test settles them by file name. */
function setup() {
  const open = new Map<string, PromiseWithResolvers<void>>();
  const sent: string[] = [];
  let uploads: readonly Upload[] = [];
  let changes = 0;
  const queue = createUploadQueue(
    (file) => {
      sent.push(file.name);
      const reply = Promise.withResolvers<void>();
      open.set(file.name, reply);
      return reply.promise;
    },
    (next) => {
      uploads = next;
      changes += 1;
    }
  );
  async function settle(name: string, error?: Error): Promise<void> {
    const reply = open.get(name);
    assert.ok(reply, `${name} is not being sent`);
    open.delete(name);
    if (error) reply.reject(error);
    else reply.resolve();
    // Lets the queue take the reply before the test looks.
    await new Promise((resolve) => setImmediate(resolve));
  }
  return {
    queue,
    sent,
    settle,
    states: () => uploads.map((upload) => `${upload.file.name} ${upload.state}`),
    uploads: () => uploads,
    changes: () => changes
  };
}

function reasonOf(uploads: readonly Upload[], name: string): string | undefined {
  const upload = uploads.find((candidate) => candidate.file.name === name);
  return upload && 'reason' in upload ? upload.reason : undefined;
}

const files = (...names: string[]) => names.map((name) => new File(['x'], name));

test('each file is sent on its own and shows uploading, then saved', async () => {
  const { queue, sent, settle, states } = setup();
  queue.add(files('a', 'b'));
  assert.deepEqual(states(), ['a uploading', 'b uploading']);
  assert.deepEqual(sent, ['a', 'b']);
  await settle('b');
  assert.deepEqual(states(), ['a uploading', 'b saved']);
});

test('no more than 3 files are in flight, and the next starts as one finishes', async () => {
  const { queue, sent, settle, states } = setup();
  queue.add(files('a', 'b', 'c', 'd', 'e'));
  assert.deepEqual(sent, ['a', 'b', 'c']);
  assert.deepEqual(states().slice(3), ['d waiting', 'e waiting']);
  await settle('b');
  assert.deepEqual(sent, ['a', 'b', 'c', 'd']);
  assert.deepEqual(states(), ['a uploading', 'b saved', 'c uploading', 'd uploading', 'e waiting']);
});

test("a refused file keeps the server's reason, and the others carry on", async () => {
  const { queue, sent, settle, states, uploads } = setup();
  queue.add(files('a', 'b', 'c', 'd'));
  await settle('a', new ApiError('rejected', 'The Document is over 30 MB.'));
  assert.deepEqual(sent, ['a', 'b', 'c', 'd']);
  assert.deepEqual(states(), ['a refused', 'b uploading', 'c uploading', 'd uploading']);
  assert.equal(reasonOf(uploads(), 'a'), 'The Document is over 30 MB.');
});

// The server never said no, so it may hold the Document, and names may repeat.
const MAY_BE_SAVED =
  'It may still have been saved: check the Documents list before retrying, as a retry can add a second copy.';

for (const [error, reason] of [
  [new ApiError('timeout', 'The request timed out. Try again.'), 'The upload timed out.'],
  [new ApiError('unreachable', 'Could not reach the API.'), 'Could not reach the API.'],
  [new Error('internal detail'), 'Could not upload the Document.']
] as const) {
  test(`an upload that got no refusal is failed, not refused: ${reason}`, async () => {
    const { queue, settle, states, uploads } = setup();
    queue.add(files('a'));
    await settle('a', error);
    assert.deepEqual(states(), ['a failed']);
    assert.equal(reasonOf(uploads(), 'a'), `${reason} ${MAY_BE_SAVED}`);
  });
}

test('retry sends only that file again, once, and drops its old reason', async () => {
  const { queue, sent, settle, states, uploads } = setup();
  queue.add(files('a', 'b'));
  await settle('a');
  await settle('b', new ApiError('rejected', 'The Document is empty.'));
  const [a, b] = uploads();
  assert.ok(a && b);
  queue.retry(b.key);
  queue.retry(b.key);
  queue.retry(a.key);
  queue.retry(99);
  assert.deepEqual(sent, ['a', 'b', 'b']);
  assert.deepEqual(states(), ['a saved', 'b uploading']);
  assert.equal(reasonOf(uploads(), 'b'), undefined);
  await settle('b');
  assert.deepEqual(states(), ['a saved', 'b saved']);
});

test('a failed file can be retried, and waits its turn behind a full queue', async () => {
  const { queue, sent, settle, states, uploads } = setup();
  queue.add(files('a', 'b', 'c', 'd'));
  await settle('a', new ApiError('timeout', 'slow'));
  const [a] = uploads();
  assert.ok(a);
  queue.retry(a.key);
  assert.deepEqual(states(), ['a waiting', 'b uploading', 'c uploading', 'd uploading']);
  await settle('c');
  assert.deepEqual(sent, ['a', 'b', 'c', 'd', 'a']);
});

test('files added while others upload wait behind them', async () => {
  const { queue, sent, settle, states } = setup();
  queue.add(files('a', 'b'));
  queue.add(files('c', 'd'));
  assert.deepEqual(states(), ['a uploading', 'b uploading', 'c uploading', 'd waiting']);
  await settle('a');
  await settle('b');
  queue.add(files('e', 'f'));
  assert.deepEqual(sent, ['a', 'b', 'c', 'd', 'e']);
  assert.equal(states().at(-1), 'f waiting');
});

test('a stopped queue sends nothing still waiting and reports no more changes', async () => {
  const { queue, sent, settle, changes } = setup();
  queue.add(files('a', 'b', 'c', 'd'));
  queue.stop();
  const reported = changes();
  await settle('a');
  await settle('b', new ApiError('rejected', 'no'));
  assert.deepEqual(sent, ['a', 'b', 'c']);
  assert.equal(changes(), reported);
});

test('a file over 30 MB is refused without being sent, and one of exactly 30 MB is sent', async () => {
  const { queue, sent, states, uploads } = setup();
  queue.add([
    new File([new Uint8Array(30_000_001)], 'over'),
    new File([new Uint8Array(30_000_000)], 'at'),
    ...files('b', 'c', 'd')
  ]);
  await new Promise((resolve) => setImmediate(resolve));
  assert.deepEqual(sent, ['at', 'b', 'c']);
  assert.deepEqual(states().slice(0, 2), ['over refused', 'at uploading']);
  assert.equal(reasonOf(uploads(), 'over'), 'The Document is over 30 MB.');
  queue.retry(0);
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(sent.includes('over'), false);
});
