import { messageFor } from '../request-core.ts';
import { createDataset, listDatasets, type DatasetSummary } from './api.ts';

export const datasetStore = $state<{
  datasets: DatasetSummary[];
  listState: 'loading' | 'loaded' | 'failed';
  listError: string;
}>({ datasets: [], listState: 'loading', listError: '' });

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
