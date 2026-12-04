import { ApiError } from '../request-core.ts';
import {
  createWorkflow,
  deleteWorkflow,
  graphNameError,
  listWorkflows,
  type SavedWorkflow
} from './api.ts';

export interface GraphStoreState {
  graphs: SavedWorkflow[];
  listState: 'idle' | 'loading' | 'loaded' | 'failed';
  listError: string;
  /** Name typed into the New Node Graph dialog. */
  nameDraft: string;
  creating: boolean;
  createError: string;
  deletingId: string | null;
  deleteError: string;
}

export const graphStore = $state<GraphStoreState>({
  graphs: [],
  listState: 'idle',
  listError: '',
  nameDraft: '',
  creating: false,
  createError: '',
  deletingId: null,
  deleteError: ''
});

export async function loadGraphList(): Promise<void> {
  graphStore.listState = 'loading';
  graphStore.listError = '';
  try {
    graphStore.graphs = await listWorkflows();
    graphStore.listState = 'loaded';
  } catch (error) {
    graphStore.listState = 'failed';
    graphStore.listError = error instanceof ApiError ? error.message : 'Could not load Node Graphs. Try again.';
  }
}

/** Saves a new empty Node Graph and returns its id, or null when it could not be saved. */
export async function createGraph(): Promise<string | null> {
  const nameError = graphNameError(graphStore.nameDraft);
  if (nameError) {
    graphStore.createError = nameError;
    return null;
  }
  graphStore.createError = '';
  graphStore.creating = true;
  try {
    const saved = await createWorkflow(graphStore.nameDraft, []);
    graphStore.graphs = [...graphStore.graphs, saved];
    graphStore.nameDraft = '';
    return saved.id;
  } catch (error) {
    graphStore.createError = error instanceof ApiError ? error.message : 'Could not save the Node Graph. Try again.';
    return null;
  } finally {
    graphStore.creating = false;
  }
}

export async function deleteGraph(id: string): Promise<void> {
  if (graphStore.deletingId) return;
  graphStore.deletingId = id;
  graphStore.deleteError = '';
  try {
    await deleteWorkflow(id);
    graphStore.graphs = graphStore.graphs.filter(graph => graph.id !== id);
  } catch (error) {
    graphStore.deleteError =
      error instanceof ApiError ? error.message : 'Could not delete the Node Graph. Try again.';
  } finally {
    graphStore.deletingId = null;
  }
}

export function disposeGraphsPage(): void {
  graphStore.nameDraft = '';
  graphStore.createError = '';
  graphStore.deleteError = '';
}
