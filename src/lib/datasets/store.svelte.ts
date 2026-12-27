import { ApiError, messageFor } from '../request-core.ts';
import {
  createDataset,
  getDataset,
  listDatasets,
  type DatasetDetail,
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
    if (open !== latestOpen) return;
    // A refusal is the server's 404: retrying cannot help, and the list must stop offering it.
    const refused = error instanceof ApiError && error.kind === 'rejected';
    if (refused) datasetStore.datasets = datasetStore.datasets.filter((other) => other.id !== id);
    const message = messageFor(error, 'Could not load the Dataset. Try again.');
    datasetStore.open = { id, state: 'failed', message, retryable: !refused };
  }
}
