import { listConnectors, type SavedConnector } from '../connectors/api.ts';
import { enabledModelIds, pickModelId } from '../llm/api.ts';
import { listPrompts, type SavedPrompt } from '../prompts/api.ts';
import {
  connectNodes,
  connectionRefusal,
  disconnectEdge,
  removeNodeFromGraph
} from '../graph-connection.ts';
import { seedMissingPositions, type GraphPosition } from '../graph-model.ts';
import { ApiError, messageFor } from '../request-core.ts';
import {
  connectorShowsModels,
  createBlankNode,
  draftFromSaved,
  draftFingerprint,
  isAutoDefaultNodeName,
  nodeKindForProvider,
  sinkNodeIds,
  updateWorkflow,
  validateWorkflowGraph,
  type SavedWorkflow,
  type WorkflowDraft,
  type WorkflowNodeDraft
} from '../workflows/api.ts';
import { getWorkflow, graphNameError, listWorkflows } from './api.ts';

const AUTOSAVE_MS = 800;

export interface GraphEditorState {
  loadState: 'idle' | 'loading' | 'loaded' | 'failed';
  loadError: string;
  workflowId: string | null;
  draft: WorkflowDraft | null;
  savedFingerprint: string;
  connectors: SavedConnector[];
  connectorsState: 'idle' | 'loading' | 'loaded' | 'failed';
  prompts: SavedPrompt[];
  promptsState: 'idle' | 'loading' | 'loaded' | 'failed';
  selectedNodeId: string | null;
  saving: boolean;
  saveError: string;
  addConnectorId: string;
  graphs: SavedWorkflow[];
}

export const graphEditorStore = $state<GraphEditorState>({
  loadState: 'idle',
  loadError: '',
  workflowId: null,
  draft: null,
  savedFingerprint: '',
  connectors: [],
  connectorsState: 'idle',
  prompts: [],
  promptsState: 'idle',
  selectedNodeId: null,
  saving: false,
  saveError: '',
  addConnectorId: '',
  graphs: []
});

let loadOperation = 0;
let saveOperation = 0;
let saveTimer: ReturnType<typeof setTimeout> | undefined;
let saveQueued = false;
let saveInFlightPromise: Promise<void> | null = null;
let draftMutationLockDepth = 0;

function draftMutationsBlocked(): boolean {
  return draftMutationLockDepth > 0 || graphEditorStore.loadState !== 'loaded';
}

async function runWithDraftMutationLock(work: () => Promise<void>): Promise<void> {
  draftMutationLockDepth += 1;
  try {
    await work();
  } finally {
    draftMutationLockDepth -= 1;
  }
}

function connectorById(id: string): SavedConnector | undefined {
  return graphEditorStore.connectors.find(connector => connector.id === id);
}

function providerForConnector(connectorId: string): string | undefined {
  return connectorById(connectorId)?.providerType;
}

function existingNodeNames(exceptId?: string): string[] {
  return (graphEditorStore.draft?.nodes ?? [])
    .filter(node => node.id !== exceptId)
    .map(node => node.name.trim())
    .filter(name => name !== '');
}

function syncNodeForConnector(node: WorkflowNodeDraft): WorkflowNodeDraft {
  const connector = connectorById(node.connectorId);
  if (!connector) return { ...node, modelId: '', promptId: '', inputNodeIds: [] };
  const kind = nodeKindForProvider(connector.providerType);
  const showsModels = connectorShowsModels(connector.providerType);
  const models = enabledModelIds(connector);
  const modelId = showsModels ? pickModelId(node.modelId, models) : '';
  if (kind === 'document') return { ...node, modelId, promptId: '', inputNodeIds: [] };
  if (kind === 'llm') return { ...node, modelId };
  return { ...node, modelId: '', promptId: '', inputNodeIds: [] };
}

function replaceDraft(draft: WorkflowDraft): boolean {
  if (draftMutationsBlocked()) return false;
  graphEditorStore.draft = draft;
  scheduleAutosave();
  return true;
}

function scheduleAutosave(): void {
  clearTimeout(saveTimer);
  saveTimer = setTimeout(() => {
    void flushAutosave();
  }, AUTOSAVE_MS);
}

function headerSaveMessage(): string {
  return graphEditorStore.saveError ? `Not saved: ${graphEditorStore.saveError}` : '';
}

export function graphEditorSaveHeader(): string {
  if (graphEditorStore.saving) return 'Saving…';
  return headerSaveMessage();
}

function cancelAutosaveTimer(): void {
  clearTimeout(saveTimer);
  saveTimer = undefined;
}

function cancelAutosave(): void {
  cancelAutosaveTimer();
  saveQueued = false;
}

function snapshotDraft(draft: WorkflowDraft): WorkflowDraft {
  return { workflowId: draft.workflowId, name: draft.name, nodes: draft.nodes };
}

async function flushPendingAutosave(): Promise<void> {
  await runWithDraftMutationLock(async () => {
    cancelAutosaveTimer();
    saveQueued = false;
    while (saveInFlightPromise) {
      await saveInFlightPromise;
    }
    const draft = graphEditorStore.draft;
    if (!draft?.workflowId) return;
    const blockMessage = autosaveBlockMessage(draft);
    if (blockMessage) return;
    if (autosaveIsUnchanged(draft)) return;
    const snapshot = snapshotDraft(draft);
    await startAutosavePut(snapshot, false);
  });
}

export function disposeGraphEditor(): void {
  const operation = ++loadOperation;
  graphEditorStore.loadState = 'idle';
  graphEditorStore.workflowId = null;
  graphEditorStore.saving = false;
  graphEditorStore.addConnectorId = '';
  void flushPendingAutosave().finally(() => {
    if (operation === loadOperation) cancelAutosave();
  });
}

export async function loadGraphEditor(workflowId: string): Promise<void> {
  const operation = ++loadOperation;
  await runWithDraftMutationLock(async () => {
    await flushPendingAutosave();
    if (operation !== loadOperation) return;
    graphEditorStore.loadState = 'loading';
    graphEditorStore.loadError = '';
    graphEditorStore.workflowId = workflowId;
  });
  if (operation !== loadOperation) return;
  try {
    const [graph, connectors, prompts, graphs] = await Promise.all([
      getWorkflow(workflowId),
      listConnectors(),
      listPrompts(),
      listWorkflows()
    ]);
    if (operation !== loadOperation) return;
    const nodes = seedMissingPositions(draftFromSaved(graph));
    const draft: WorkflowDraft = { workflowId: graph.id, name: graph.name, nodes };
    graphEditorStore.draft = draft;
    graphEditorStore.savedFingerprint = draftFingerprint(draft);
    graphEditorStore.connectors = connectors;
    graphEditorStore.prompts = prompts;
    graphEditorStore.graphs = graphs;
    graphEditorStore.connectorsState = 'loaded';
    graphEditorStore.promptsState = 'loaded';
    graphEditorStore.loadState = 'loaded';
    graphEditorStore.selectedNodeId = defaultSelectedNode(nodes);
    graphEditorStore.saveError = '';
    if (connectors[0]) graphEditorStore.addConnectorId = connectors[0].id;
  } catch (error) {
    if (operation !== loadOperation) return;
    graphEditorStore.loadState = 'failed';
    graphEditorStore.loadError = messageFor(error, 'Could not load the Node Graph. Try again.');
  }
}

function defaultSelectedNode(nodes: WorkflowNodeDraft[]): string | null {
  const llm = nodes.find(node => {
    const connector = connectorById(node.connectorId);
    return connector && nodeKindForProvider(connector.providerType) === 'llm';
  });
  return llm?.id ?? nodes[0]?.id ?? null;
}

export function setGraphName(name: string): void {
  const draft = graphEditorStore.draft;
  if (!draft) return;
  replaceDraft({ ...draft, name });
}

export function selectGraphNode(nodeId: string): void {
  graphEditorStore.selectedNodeId = nodeId;
}

export function connectRefusalFor(sourceId: string, targetId: string): string | null {
  const draft = graphEditorStore.draft;
  if (!draft) return 'Invalid Workflow.';
  return connectionRefusal(draft.nodes, sourceId, targetId, providerForConnector);
}

export function connectGraphNodes(sourceId: string, targetId: string): void {
  const draft = graphEditorStore.draft;
  if (!draft) return;
  if (connectRefusalFor(sourceId, targetId)) return;
  replaceDraft({ ...draft, nodes: connectNodes(draft.nodes, sourceId, targetId) });
}

export function disconnectGraphEdge(sourceId: string, targetId: string): void {
  const draft = graphEditorStore.draft;
  if (!draft) return;
  replaceDraft({ ...draft, nodes: disconnectEdge(draft.nodes, sourceId, targetId) });
}

export function removeGraphNodes(nodeIds: readonly string[]): void {
  const draft = graphEditorStore.draft;
  if (!draft) return;
  let nodes = draft.nodes;
  for (const id of nodeIds) nodes = removeNodeFromGraph(nodes, id);
  if (!replaceDraft({ ...draft, nodes })) return;
  graphEditorStore.selectedNodeId = defaultSelectedNode(nodes);
}

export function setGraphNodePosition(nodeId: string, position: GraphPosition): void {
  const draft = graphEditorStore.draft;
  if (!draft) return;
  const nodes = draft.nodes.map(node =>
    node.id === nodeId ? { ...node, position: { x: position.x, y: position.y } } : node
  );
  replaceDraft({ ...draft, nodes });
}

export function addGraphNodeFromConnector(connectorId: string): void {
  const draft = graphEditorStore.draft;
  if (!draft || !connectorId) return;
  const connector = connectorById(connectorId);
  if (!connector || !nodeKindForProvider(connector.providerType)) return;
  const base = createBlankNode(existingNodeNames(), connector.name || 'Node');
  const node = syncNodeForConnector({ ...base, connectorId });
  const placed = seedMissingPositions([...draft.nodes, node]);
  const added = placed.find(entry => entry.id === node.id);
  if (!added) return;
  if (!replaceDraft({ ...draft, nodes: [...draft.nodes, added] })) return;
  graphEditorStore.selectedNodeId = added.id;
}

export function patchGraphNode(nodeId: string, patch: Partial<WorkflowNodeDraft>): void {
  const draft = graphEditorStore.draft;
  if (!draft) return;
  const nodes = draft.nodes.map(node => {
    if (node.id !== nodeId) return node;
    let next = { ...node, ...patch };
    if ('connectorId' in patch && patch.connectorId !== undefined) {
      const connector = connectorById(patch.connectorId);
      const defaultName = connector?.name ?? 'Node';
      if (node.name.trim() === '' || isAutoDefaultNodeName(node.name)) {
        next.name = createBlankNode(existingNodeNames(nodeId), defaultName).name;
      }
      next = syncNodeForConnector(next);
    }
    if ('name' in patch) next = { ...next, name: patch.name ?? next.name };
    return next;
  });
  replaceDraft({ ...draft, nodes });
}

export function removeGraphNode(nodeId: string): void {
  removeGraphNodes([nodeId]);
}

export function graphEditorSinkIds(): Record<string, true> {
  return sinkNodeIds(graphEditorStore.draft?.nodes ?? []);
}

export function connectorSelectItems(): { value: string; label: string }[] {
  return graphEditorStore.connectors
    .filter(connector => nodeKindForProvider(connector.providerType))
    .map(connector => ({ value: connector.id, label: connector.name }));
}

export function graphSelectItems(): { value: string; label: string }[] {
  return graphEditorStore.graphs.map(graph => ({ value: graph.id, label: graph.name }));
}

export function promptSelectItems(): { value: string; label: string }[] {
  return graphEditorStore.prompts.map(prompt => ({ value: prompt.id, label: prompt.name }));
}

function autosaveBlockMessage(draft: WorkflowDraft): string | null {
  const nameError = graphNameError(draft.name);
  if (nameError) return nameError;
  const validation = validateWorkflowGraph(draft.name, draft.nodes, providerForConnector);
  if (validation.kind === 'invalid') return validation.message;
  return null;
}

function autosaveIsUnchanged(draft: WorkflowDraft): boolean {
  return draftFingerprint(draft) === graphEditorStore.savedFingerprint;
}

function acknowledgeAutosaveSuccess(
  saved: SavedWorkflow,
  submittedFingerprint: string,
  loadAtSave: number
): void {
  const live = graphEditorStore.draft;
  if (live?.workflowId !== saved.id) return;
  const savedDraft: WorkflowDraft = {
    workflowId: saved.id,
    name: saved.name,
    nodes: seedMissingPositions(draftFromSaved(saved))
  };
  graphEditorStore.savedFingerprint = draftFingerprint(savedDraft);
  const publishDraft =
    loadAtSave === loadOperation
    && graphEditorStore.workflowId === saved.id
    && draftFingerprint(live) === submittedFingerprint;
  if (publishDraft) graphEditorStore.draft = savedDraft;
}

function startAutosavePut(snapshot: WorkflowDraft, chainOnQueue: boolean): Promise<void> {
  const activeUi = graphEditorStore.workflowId === snapshot.workflowId;
  if (activeUi) {
    graphEditorStore.saving = true;
    graphEditorStore.saveError = '';
  }
  const flight = writeAutosave(snapshot).finally(() => {
    graphEditorStore.saving = false;
    if (saveInFlightPromise === flight) saveInFlightPromise = null;
    if (!chainOnQueue || !saveQueued) return;
    saveQueued = false;
    void flushAutosave();
  });
  saveInFlightPromise = flight;
  return flight;
}

async function writeAutosave(snapshot: WorkflowDraft): Promise<void> {
  const targetId = snapshot.workflowId;
  if (!targetId) return;
  const operation = ++saveOperation;
  const submittedFingerprint = draftFingerprint(snapshot);
  const loadAtSave = loadOperation;
  try {
    const saved = await updateWorkflow(targetId, snapshot.name, snapshot.nodes);
    if (operation !== saveOperation) return;
    acknowledgeAutosaveSuccess(saved, submittedFingerprint, loadAtSave);
  } catch (error) {
    if (operation !== saveOperation) return;
    if (loadAtSave !== loadOperation) return;
    if (graphEditorStore.workflowId !== targetId) return;
    graphEditorStore.saveError =
      error instanceof ApiError ? error.message : 'Could not save the Node Graph. Try again.';
  }
}

async function flushAutosave(): Promise<void> {
  if (saveInFlightPromise) {
    saveQueued = true;
    return;
  }
  const draft = graphEditorStore.draft;
  if (!draft?.workflowId) return;

  const blockMessage = autosaveBlockMessage(draft);
  if (blockMessage) {
    if (graphEditorStore.workflowId === draft.workflowId) graphEditorStore.saveError = blockMessage;
    return;
  }

  if (autosaveIsUnchanged(draft)) {
    if (graphEditorStore.workflowId === draft.workflowId) graphEditorStore.saveError = '';
    return;
  }

  const snapshot = snapshotDraft(draft);
  await startAutosavePut(snapshot, true);
}