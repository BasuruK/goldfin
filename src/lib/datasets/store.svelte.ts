import { ApiError, messageFor } from '../request-core.ts';
import {
  createDataset,
  deleteDataset,
  deleteDocument,
  getDataset,
  listDatasets,
  renameDataset,
  type DatasetDetail,
  type DatasetDocument,
  type DatasetSummary
} from './api.ts';

export const TEST_DATA_PATH = '/evaluations/test-data/';
export const datasetHref = (id: string) => `${TEST_DATA_PATH}?dataset=${encodeURIComponent(id)}`;

type OpenDataset = { id: string } & (
  | { state: 'loading' }
  | { state: 'loaded'; dataset: DatasetDetail }
  | { state: 'failed'; message: string; retryable: boolean }
);

export const datasetStore = $state<{
  datasets: DatasetSummary[];
  listState: 'loading' | 'loaded' | 'failed';
  listError: string;
  /** The last Dataset asked for, or null before the first. */
  open: OpenDataset | null;
  /** Uploads not yet settled, by Dataset id. */
  sending: Record<string, number>;
}>({ datasets: [], listState: 'loading', listError: '', open: null, sending: {} });

// The store outlives the page, so a load from an earlier visit can answer after a newer one.
let latestLoad = 0;

export async function loadDatasetList(): Promise<void> {
  const load = ++latestLoad;
  datasetStore.listState = 'loading';
  try {
    const datasets = await listDatasets();
    if (load !== latestLoad) return;
    datasetStore.datasets = datasets;
    datasetStore.listState = 'loaded';
  } catch (error) {
    if (load !== latestLoad) return;
    datasetStore.listState = 'failed';
    datasetStore.listError = messageFor(error, 'Could not load Datasets. Try again.');
  }
}

// A list load still in flight may have been read before a change, so it is asked for again.
function reloadListInFlight(): void {
  if (datasetStore.listState === 'loading') void loadDatasetList();
}

export async function addDataset(name: string): Promise<void> {
  const created = await createDataset(name);
  // A list read after the save may have answered first and hold it already.
  datasetStore.datasets = [
    ...datasetStore.datasets.filter((other) => other.id !== created.id),
    created
  ];
  reloadListInFlight();
}

// A slow reply for a previously chosen Dataset must not replace the current one.
let latestOpen = 0;
// Changes applied to an open Dataset, so a refresh that one overtook knows to read again.
let changes = 0;

export async function openDataset(id: string): Promise<void> {
  const open = ++latestOpen;
  datasetStore.open = { id, state: 'loading' };
  try {
    const dataset = await getDataset(id);
    if (open !== latestOpen) return;
    datasetStore.open = { id, state: 'loaded', dataset };
  } catch (error) {
    if (open === latestOpen) showLoadFailure(id, error);
  }
}

/** The server answered no, so nothing changed. Any other failure may have come after a change. */
function isRefusal(error: unknown): boolean {
  return error instanceof ApiError && error.kind === 'rejected';
}

function updateSummary(id: string, update: (summary: DatasetSummary) => DatasetSummary): void {
  datasetStore.datasets = datasetStore.datasets.map((d) => (d.id === id ? update(d) : d));
}

function forgetDataset(id: string): void {
  datasetStore.datasets = datasetStore.datasets.filter((other) => other.id !== id);
}

function showLoadFailure(id: string, error: unknown): void {
  // A refusal is the server's 404: retrying cannot help, and the list must stop offering it.
  const refused = isRefusal(error);
  if (refused) forgetDataset(id);
  const message = messageFor(error, 'Could not load the Dataset. Try again.');
  datasetStore.open = { id, state: 'failed', message, retryable: !refused };
}

/** The open Dataset to apply a change to `id` to, as it is now, or null if there is none. */
function openAfterChange(id: string): DatasetDetail | null {
  const open = datasetStore.open;
  if (open?.id !== id) return null;
  // A load or refresh still in flight may have been read before the change.
  if (open.state !== 'loaded') {
    void openDataset(id);
    return null;
  }
  changes++;
  return open.dataset;
}

/** Counts a Document in or out. A loaded Dataset knows its count, so no change is counted twice. */
function recount(id: string, dataset: DatasetDetail | null, change: 1 | -1): void {
  updateSummary(id, (d) => ({
    ...d,
    documentCount: dataset?.documents.length ?? d.documentCount + change
  }));
  reloadListInFlight();
}

/** Puts an uploaded Document in its Dataset without reloading either view. */
export function addDocument(datasetId: string, document: DatasetDocument): void {
  const dataset = openAfterChange(datasetId);
  // A refresh may already hold it, and the table needs unique ids.
  if (dataset?.documents.every((held) => held.id !== document.id)) {
    dataset.documents.push(document);
  }
  recount(datasetId, dataset, 1);
}

function countSending(id: string, change: 1 | -1): void {
  datasetStore.sending[id] = (datasetStore.sending[id] ?? 0) + change;
}

/** Counts an upload until it settles, which can be after the page that sent it is gone. */
export async function trackUpload(datasetId: string, upload: Promise<void>): Promise<void> {
  countSending(datasetId, 1);
  try {
    await upload;
  } finally {
    countSending(datasetId, -1);
  }
}

/** Reads the open Dataset again without showing it as loading. Unless it is gone, a failure keeps it. */
export async function refreshDataset(id: string): Promise<void> {
  if (datasetStore.open?.id !== id || datasetStore.open.state !== 'loaded') return;
  const refresh = ++latestOpen;
  const seen = changes;
  try {
    const dataset = await getDataset(id);
    if (refresh !== latestOpen) return;
    // A change applied while this was on its way may be missing from it.
    if (seen !== changes) return await refreshDataset(id);
    datasetStore.open = { id, state: 'loaded', dataset };
    updateSummary(id, (d) => ({ ...d, documentCount: dataset.documents.length }));
  } catch (error) {
    // Whatever asked for this already shows why it failed.
    if (refresh === latestOpen && isRefusal(error)) showLoadFailure(id, error);
  }
}

// One rename at a time, so they are saved and answered in the order they were asked.
let lastRename: Promise<unknown> = Promise.resolve();

export function changeDatasetName(id: string, name: string): Promise<void> {
  const renamed = lastRename.then(() => saveName(id, name));
  lastRename = renamed.catch(() => undefined);
  return renamed;
}

async function saveName(id: string, name: string): Promise<void> {
  const saved = await renameDataset(id, name);
  updateSummary(id, (d) => ({ ...d, name: saved.name }));
  reloadListInFlight();
  const dataset = openAfterChange(id);
  if (dataset) dataset.name = saved.name;
}

/** Whether the server says it has no such Dataset. */
async function isGone(id: string): Promise<boolean> {
  return getDataset(id).then(() => false, isRefusal);
}

export async function removeDataset(id: string): Promise<void> {
  try {
    await deleteDataset(id);
  } catch (error) {
    // Gone all the same: deleted earlier, or by this request with its reply lost.
    if (!(await isGone(id))) {
      if (isRefusal(error)) throw error;
      void refreshDataset(id);
      // The server erases bytes before rows, so a delete that stopped partway still lists them all.
      const cause = messageFor(error, 'Could not delete the Dataset.');
      throw new Error(
        `${cause} Some Documents may already be erased, even if still listed. Delete again to finish.`,
        { cause: error }
      );
    }
  }
  forgetDataset(id);
  reloadListInFlight();
}

/** Whether the open Dataset, as last read, no longer lists the Document. */
function isUnlisted(datasetId: string, documentId: string): boolean {
  const open = datasetStore.open;
  return (
    open?.id === datasetId &&
    open.state === 'loaded' &&
    open.dataset.documents.every((held) => held.id !== documentId)
  );
}

export async function removeDocument(datasetId: string, documentId: string): Promise<void> {
  try {
    await deleteDocument(datasetId, documentId);
  } catch (error) {
    await refreshDataset(datasetId);
    // Gone all the same: removed earlier, or by this request with its reply lost.
    if (!isUnlisted(datasetId, documentId)) {
      if (isRefusal(error)) throw error;
      const cause = messageFor(error, 'Could not delete the Document.');
      throw new Error(
        `${cause} It may already be erased, even if still listed. Remove it again to finish.`,
        { cause: error }
      );
    }
  }
  const dataset = openAfterChange(datasetId);
  if (dataset) dataset.documents = dataset.documents.filter((held) => held.id !== documentId);
  recount(datasetId, dataset, -1);
}
