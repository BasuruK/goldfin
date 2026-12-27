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
}>({ datasets: [], listState: 'loading', listError: '', open: null });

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
  datasetStore.datasets = [...datasetStore.datasets, created];
}

// A slow reply for a previously chosen Dataset must not replace the current one.
let latestOpen = 0;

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
  latestOpen++;
  return open.dataset;
}

/** Puts an uploaded Document in its Dataset without reloading either view. */
export function addDocument(datasetId: string, document: DatasetDocument): void {
  // Not a list reload, which would swap the table for "Loading Datasets…".
  datasetStore.datasets = datasetStore.datasets.map((d) =>
    d.id === datasetId ? { ...d, documentCount: d.documentCount + 1 } : d
  );
  const dataset = openAfterChange(datasetId);
  // A refresh may already hold it, and the table needs unique ids.
  if (dataset?.documents.every((held) => held.id !== document.id)) {
    dataset.documents.push(document);
  }
}

/** Reads the open Dataset again without showing it as loading. Unless it is gone, a failure keeps it. */
export async function refreshDataset(id: string): Promise<void> {
  if (datasetStore.open?.id !== id || datasetStore.open.state !== 'loaded') return;
  const refresh = ++latestOpen;
  try {
    const dataset = await getDataset(id);
    if (refresh !== latestOpen) return;
    datasetStore.open = { id, state: 'loaded', dataset };
    datasetStore.datasets = datasetStore.datasets.map((d) =>
      d.id === id ? { ...d, documentCount: dataset.documents.length } : d
    );
  } catch (error) {
    // Whatever asked for this already shows why it failed.
    if (refresh === latestOpen && isRefusal(error)) showLoadFailure(id, error);
  }
}

export async function changeDatasetName(id: string, name: string): Promise<void> {
  const saved = await renameDataset(id, name);
  datasetStore.datasets = datasetStore.datasets.map((d) =>
    d.id === id ? { ...d, name: saved.name } : d
  );
  reloadListInFlight();
  const dataset = openAfterChange(id);
  if (dataset) dataset.name = saved.name;
}

export async function removeDataset(id: string): Promise<void> {
  try {
    await deleteDataset(id);
  } catch (error) {
    if (isRefusal(error)) throw error;
    void refreshDataset(id);
    // The server erases bytes before rows, so a delete that stopped partway still lists them all.
    const cause = messageFor(error, 'Could not delete the Dataset.');
    throw new Error(
      `${cause} Some Documents may already be erased, even if still listed. Delete again to finish.`,
      { cause: error }
    );
  }
  forgetDataset(id);
  reloadListInFlight();
}

export async function removeDocument(datasetId: string, documentId: string): Promise<void> {
  const unlisted = (held: DatasetDocument) => held.id !== documentId;
  try {
    await deleteDocument(datasetId, documentId);
  } catch (error) {
    if (isRefusal(error)) throw error;
    await refreshDataset(datasetId);
    const open = datasetStore.open;
    // Gone from a fresh reading: the delete happened and only its reply was lost.
    if (
      open?.id === datasetId &&
      open.state === 'loaded' &&
      open.dataset.documents.every(unlisted)
    ) {
      return;
    }
    const cause = messageFor(error, 'Could not delete the Document.');
    throw new Error(
      `${cause} It may already be erased, even if still listed. Remove it again to finish.`,
      { cause: error }
    );
  }
  datasetStore.datasets = datasetStore.datasets.map((d) =>
    d.id === datasetId ? { ...d, documentCount: d.documentCount - 1 } : d
  );
  reloadListInFlight();
  const dataset = openAfterChange(datasetId);
  if (dataset) dataset.documents = dataset.documents.filter(unlisted);
}
