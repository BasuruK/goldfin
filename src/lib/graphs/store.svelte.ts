import { messageFor } from '../request-core.ts';
import {
  createWorkflow,
  deleteWorkflow,
  graphNameError,
  listWorkflows,
  patchWorkflow,
  type SavedWorkflow
} from './api.ts';

import {
  createSavedWorkflow,
  deleteSavedWorkflow,
  listSavedWorkflows,
  patchSavedWorkflow
} from '../workflows/api.ts';

interface GraphStoreState {
  graphs: (SavedWorkflow & { graphName?: string })[];
  graphOptions: { value: string; label: string }[];
  graphId: string;
  listState: 'idle' | 'loading' | 'loaded' | 'failed';
  listError: string;
  nameDraft: string;
  creating: boolean;
  createError: string;
  deletingId: string | null;
  deleteError: string;
}

export function createFolderStore(workflows: boolean) {
  const kind = workflows ? 'Workflow' : 'Node Graph';
  const edit = workflows ? patchSavedWorkflow : patchWorkflow;
  const remove = workflows ? deleteSavedWorkflow : deleteWorkflow;
  const graphStore = $state<GraphStoreState>({
    graphs: [],
    graphOptions: [],
    graphId: '',
    listState: 'idle',
    listError: '',
    nameDraft: '',
    creating: false,
    createError: '',
    deletingId: null,
    deleteError: ''
  });

  async function loadGraphList(): Promise<void> {
    graphStore.listState = 'loading';
    graphStore.listError = '';
    try {
      if (workflows) {
        const [entries, graphs] = await Promise.all([listSavedWorkflows(), listWorkflows()]);
        graphStore.graphs = entries;
        graphStore.graphOptions = graphs.map(({ id, name }) => ({ value: id, label: name }));
      } else {
        graphStore.graphs = await listWorkflows();
      }
      graphStore.listState = 'loaded';
    } catch (error) {
      graphStore.listState = 'failed';
      graphStore.listError = messageFor(error, `Could not load ${kind}s. Try again.`);
    }
  }

  async function createGraph(): Promise<string | null> {
    const nameError = graphNameError(graphStore.nameDraft, kind);
    if (nameError) {
      graphStore.createError = nameError;
      return null;
    }
    graphStore.createError = '';
    graphStore.creating = true;
    try {
      const saved = workflows
        ? await createSavedWorkflow(graphStore.nameDraft, graphStore.graphId)
        : await createWorkflow(graphStore.nameDraft, []);
      graphStore.graphs = [...graphStore.graphs, saved];
      graphStore.nameDraft = '';
      return saved.id;
    } catch (error) {
      graphStore.createError = messageFor(error, `Could not save the ${kind}. Try again.`);
      return null;
    } finally {
      graphStore.creating = false;
    }
  }

  async function updateGraph(id: string, patch: { name?: string; color?: string }): Promise<void> {
    const saved = await edit(id, patch);
    // A slow earlier save must not overwrite a later one that already landed.
    graphStore.graphs = graphStore.graphs.map((graph) =>
      graph.id === id && Date.parse(saved.updatedAt) >= Date.parse(graph.updatedAt) ? saved : graph
    );
  }

  async function deleteGraph(id: string): Promise<void> {
    if (graphStore.deletingId) return;
    graphStore.deletingId = id;
    graphStore.deleteError = '';
    try {
      await remove(id);
      graphStore.graphs = graphStore.graphs.filter((graph) => graph.id !== id);
    } catch (error) {
      graphStore.deleteError = messageFor(error, `Could not delete the ${kind}. Try again.`);
    } finally {
      graphStore.deletingId = null;
    }
  }

  return { kind, graphStore, loadGraphList, createGraph, updateGraph, deleteGraph } as const;
}
