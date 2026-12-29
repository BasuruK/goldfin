import { listConnectors, type SavedConnector } from '../connectors/api.ts';
import { listDatasets, type DatasetSummary } from '../datasets/api.ts';
import { enabledModelIds, pickModelId } from '../llm/api.ts';
import { listPrompts, type SavedPrompt } from '../prompts/api.ts';
import {
  connectNodes,
  connectionRefusal,
  disconnectEdge,
  isDocumentSource,
  keepSourceInput,
  missingDatasetError,
  removeNodeFromGraph,
  sourceInputError
} from '../graph-connection.ts';
import {
  badgeForConnector,
  GRAPH_NODE_WIDTH,
  GRAPH_NODE_HEIGHT,
  seedMissingPositions,
  type GraphPosition,
  type Ports,
  type GraphNodeOutcome,
  layeredLayout
} from '../graph-model.ts';
import { ApiError, messageFor } from '../request-core.ts';
import {
  connectorShowsModels,
  createBlankNode,
  draftFromSaved,
  draftFingerprint,
  isAutoDefaultNodeName,
  nodeKindForConnector,
  sinkNodeIds,
  updateWorkflow,
  validateWorkflowGraph,
  type SavedWorkflow,
  type WorkflowDraft,
  type WorkflowNodeDraft
} from '../workflows/api.ts';
import { checkToonSamples, getWorkflow, graphNameError, listWorkflows } from './api.ts';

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
  datasets: DatasetSummary[];
  datasetsState: 'idle' | 'loading' | 'loaded' | 'failed';
  datasetsError: string;
  selectedNodeId: string | null;
  saving: boolean;
  saveError: string;
  graphs: SavedWorkflow[];
  samples: Record<string, string>;
  checks: Record<string, GraphNodeOutcome>;
  checking: boolean;
  checkMessage: string;
  canUndo: boolean;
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
  datasets: [],
  datasetsState: 'idle',
  datasetsError: '',
  selectedNodeId: null,
  saving: false,
  saveError: '',
  graphs: [],
  samples: {},
  checks: {},
  checking: false,
  checkMessage: '',
  canUndo: false
});

let checkOperation = 0;
let undo: WorkflowDraft[] = [];
let loadOperation = 0;
let datasetsOperation = 0;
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
  return graphEditorStore.connectors.find((connector) => connector.id === id);
}

function existingNodeNames(exceptId?: string): string[] {
  return (graphEditorStore.draft?.nodes ?? [])
    .filter((node) => node.id !== exceptId)
    .map((node) => node.name.trim())
    .filter((name) => name !== '');
}

function syncNodeForConnector(node: WorkflowNodeDraft): WorkflowNodeDraft {
  const connector = connectorById(node.connectorId);
  if (!connector) return { ...node, modelId: '', promptId: '', inputNodeIds: [] };
  const kind = nodeKindForConnector(connector);
  const showsModels = connectorShowsModels(connector.providerType);
  const models = enabledModelIds(connector);
  const modelId = showsModels ? pickModelId(node.modelId, models) : '';
  if (kind === 'document') return documentNode(node, modelId);
  if (kind === 'llm') return { ...node, modelId };
  return { ...node, modelId: '', promptId: '', inputNodeIds: [] };
}

function documentNode(node: WorkflowNodeDraft, modelId: string): WorkflowNodeDraft {
  const wired = keepSourceInput(graphEditorStore.draft?.nodes ?? [], node);
  const next = { ...wired, modelId, promptId: '' };
  delete next.format;
  return next;
}

let keyRun: { nodeId: string; before: WorkflowDraft } | null = null;

/** Arrow presses on one node are one move, so a run of them keeps only its first Undo entry. */
function remember(draft: WorkflowDraft, keyMoved: string | null): void {
  if (keyMoved && keyMoved === keyRun?.nodeId && undo.at(-1) === keyRun.before) return;
  undo.push(draft);
  if (undo.length > 50) undo.shift();
  keyRun = keyMoved ? { nodeId: keyMoved, before: draft } : null;
}

function replaceDraft(draft: WorkflowDraft, keyMoved: string | null = null): boolean {
  if (draftMutationsBlocked()) return false;
  if (graphEditorStore.draft) remember(graphEditorStore.draft, keyMoved);
  graphEditorStore.canUndo = true;
  invalidateChecks();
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
  invalidateChecks();
  graphEditorStore.samples = {};
  graphEditorStore.canUndo = false;
  undo = [];
  const operation = ++loadOperation;
  graphEditorStore.loadState = 'idle';
  graphEditorStore.workflowId = null;
  graphEditorStore.saving = false;
  void flushPendingAutosave().finally(() => {
    if (operation === loadOperation) cancelAutosave();
  });
}

/** Loads apart from the Node Graph, so a failure here leaves the graph and its saved choice open. */
export async function loadGraphDatasets(): Promise<void> {
  const operation = ++datasetsOperation;
  graphEditorStore.datasets = [];
  graphEditorStore.datasetsState = 'loading';
  try {
    const datasets = await listDatasets();
    if (operation !== datasetsOperation) return;
    graphEditorStore.datasets = datasets;
    graphEditorStore.datasetsState = 'loaded';
  } catch (error) {
    if (operation !== datasetsOperation) return;
    graphEditorStore.datasetsState = 'failed';
    graphEditorStore.datasetsError = messageFor(error, 'Could not load Datasets. Try again.');
  }
}

/** A chosen Dataset that the loaded list does not hold. The server refuses to save such a node. */
export function isDatasetUnlisted({ datasetId }: WorkflowNodeDraft): boolean {
  if (!datasetId || graphEditorStore.datasetsState !== 'loaded') return false;
  return !graphEditorStore.datasets.some((dataset) => dataset.id === datasetId);
}

export async function loadGraphEditor(workflowId: string): Promise<void> {
  invalidateChecks();
  graphEditorStore.samples = {};
  graphEditorStore.canUndo = false;
  undo = [];
  const operation = ++loadOperation;
  await runWithDraftMutationLock(async () => {
    await flushPendingAutosave();
    if (operation !== loadOperation) return;
    graphEditorStore.loadState = 'loading';
    graphEditorStore.loadError = '';
    graphEditorStore.workflowId = workflowId;
  });
  if (operation !== loadOperation) return;
  void loadGraphDatasets();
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
  } catch (error) {
    if (operation !== loadOperation) return;
    graphEditorStore.loadState = 'failed';
    graphEditorStore.loadError = messageFor(error, 'Could not load the Node Graph. Try again.');
  }
}

function defaultSelectedNode(nodes: WorkflowNodeDraft[]): string | null {
  const llm = nodes.find((node) => {
    const connector = connectorById(node.connectorId);
    return connector && nodeKindForConnector(connector) === 'llm';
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
  return connectionRefusal(draft.nodes, sourceId, targetId, connectorById);
}

export function connectGraphNodes(sourceId: string, targetId: string, ports: Ports): void {
  const draft = graphEditorStore.draft;
  if (!draft) return;
  if (connectRefusalFor(sourceId, targetId)) return;
  replaceDraft({ ...draft, nodes: connectNodes(draft.nodes, sourceId, targetId, ports) });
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

export function setGraphNodePosition(nodeId: string, position: GraphPosition, byKey = false): void {
  const draft = graphEditorStore.draft;
  if (!draft) return;
  const nodes = draft.nodes.map((node) =>
    node.id === nodeId ? { ...node, position: { x: position.x, y: position.y } } : node
  );
  replaceDraft({ ...draft, nodes }, byKey ? nodeId : null);
}

export function addGraphNodeFromConnector(connectorId: string): void {
  const draft = graphEditorStore.draft;
  if (!draft || !connectorId) return;
  if (
    connectorId === 'file' ||
    connectorId === 'dataset' ||
    connectorId === 'display' ||
    connectorId === 'toon-json'
  ) {
    addOperation(draft, connectorId);
    return;
  }
  const connector = connectorById(connectorId);
  if (!connector || !nodeKindForConnector(connector)) return;
  const base = createBlankNode(existingNodeNames(), connector.name || 'Node');
  const node = syncNodeForConnector({ ...base, connectorId });
  appendNode(draft, node);
}

export function patchGraphNode(nodeId: string, patch: Partial<WorkflowNodeDraft>): void {
  const draft = graphEditorStore.draft;
  if (!draft) return;
  const nodes = draft.nodes.map((node) => {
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

export function connectorSelectItems() {
  return graphEditorStore.connectors
    .filter((connector) => nodeKindForConnector(connector))
    .map((connector) => {
      const badge = badgeForConnector(connector);
      return { value: connector.id, label: connector.name, type: badge === 'REST' ? 'WEB' : badge };
    });
}

export function graphSelectItems(): { value: string; label: string }[] {
  return graphEditorStore.graphs.map((graph) => ({ value: graph.id, label: graph.name }));
}

export function promptSelectItems(): { value: string; label: string }[] {
  return graphEditorStore.prompts.map((prompt) => ({ value: prompt.id, label: prompt.name }));
}

function autosaveBlockMessage(draft: WorkflowDraft): string | null {
  const nameError = graphNameError(draft.name);
  if (nameError) return nameError;
  const validation = validateWorkflowGraph(draft.name, draft.nodes, connectorById);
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
    loadAtSave === loadOperation &&
    graphEditorStore.workflowId === saved.id &&
    draftFingerprint(live) === submittedFingerprint;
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
function addOperation(
  draft: WorkflowDraft,
  operation: NonNullable<WorkflowNodeDraft['operation']>
): void {
  const id = Math.max(0, ...draft.nodes.map((node) => node.displayId ?? 0)) + 1;
  const names = {
    display: 'Display',
    'toon-json': 'TOON → JSON',
    file: 'File',
    dataset: 'Dataset'
  };
  const name = names[operation];
  const node: WorkflowNodeDraft = { ...createBlankNode(existingNodeNames(), name), operation };
  if (operation === 'display') node.displayId = id;
  appendNode(draft, node);
}

function appendNode(draft: WorkflowDraft, node: WorkflowNodeDraft): void {
  const anchor = draft.nodes.find(
    (entry) => entry.id === graphEditorStore.selectedNodeId
  )?.position;
  const offset = isDocumentSource(node) ? -1 : 1;
  const x = anchor ? anchor.x + offset * (GRAPH_NODE_WIDTH + 84) : 0;
  let y = anchor?.y ?? 0;
  const occupied = draft.nodes.flatMap((entry) => (entry.position ? [entry.position] : []));
  while (
    occupied.some(
      (pos) =>
        Math.abs(pos.x - x) < GRAPH_NODE_WIDTH + 24 && Math.abs(pos.y - y) < GRAPH_NODE_HEIGHT + 24
    )
  ) {
    y += GRAPH_NODE_HEIGHT + 64;
  }
  const nodes = [...draft.nodes, { ...node, position: { x, y } }];
  if (replaceDraft({ ...draft, nodes })) selectGraphNode(node.id);
}

export function undoGraphEdit(): void {
  if (draftMutationsBlocked()) return;
  const previous = undo.pop();
  if (!previous) return;
  invalidateChecks();
  graphEditorStore.canUndo = undo.length > 0;
  graphEditorStore.draft = previous;
  graphEditorStore.selectedNodeId = defaultSelectedNode(previous.nodes);
  scheduleAutosave();
}

function invalidateChecks(): void {
  checkOperation++;
  graphEditorStore.checks = {};
  graphEditorStore.checkMessage = '';
  graphEditorStore.checking = false;
}

export function sampleFor(node: WorkflowNodeDraft): string {
  const custom = graphEditorStore.samples[node.id];
  if (custom !== undefined) return custom;
  if (node.format === 'toon') return 'invoice: INV-042\ntotal: 248.50';
  if (node.format === 'json') return '{"invoice":"INV-042","total":248.50}';
  return 'Invoice INV-042 · USD 248.50';
}

export function setSample(nodeId: string, sample: string): void {
  invalidateChecks();
  graphEditorStore.samples[nodeId] = sample;
}

function configurationError(
  node: WorkflowNodeDraft,
  source: WorkflowNodeDraft | undefined
): string | null {
  const connector = connectorById(node.connectorId);
  const problem = sourceInputError(source, node, connector);
  if (problem) return problem;
  if (isDocumentSource(node))
    return isDatasetUnlisted(node) ? 'Choose a Dataset' : missingDatasetError(node);
  if (node.operation) return node.inputNodeIds.length === 1 ? null : 'Connect one input';
  return connectorError(node, connector);
}

function connectorError(
  node: WorkflowNodeDraft,
  connector: SavedConnector | undefined
): string | null {
  if (!connector) return 'Missing Connector';
  if (
    connectorShowsModels(connector.providerType) &&
    !enabledModelIds(connector).includes(node.modelId)
  )
    return 'Choose a model';
  if (nodeKindForConnector(connector) !== 'llm') return null;
  if (!graphEditorStore.prompts.some((prompt) => prompt.id === node.promptId))
    return 'Choose a Prompt';
  return node.inputNodeIds.length ? null : 'Connect an input';
}

function sampleError(node: WorkflowNodeDraft, invalid: Set<string>): string | null {
  if (!sampleFor(node).trim()) return 'Empty sample';
  if (invalid.has(node.id)) return 'Invalid TOON sample';
  if (node.format === 'json') {
    try {
      JSON.parse(sampleFor(node));
    } catch {
      return 'Invalid JSON sample';
    }
  }
  return null;
}

function nameError(
  node: WorkflowNodeDraft,
  nodes: Record<string, WorkflowNodeDraft>
): string | null {
  if (!node.name.trim()) return 'Enter a name';
  return Object.values(nodes).some(
    (other) => other.id !== node.id && other.name.trim() === node.name.trim()
  )
    ? 'Duplicate name'
    : null;
}

function nodeCheck(
  node: WorkflowNodeDraft,
  nodes: Record<string, WorkflowNodeDraft>,
  invalid: Set<string>,
  source: WorkflowNodeDraft | undefined
): GraphNodeOutcome {
  const problem = nameError(node, nodes) ?? configurationError(node, source);
  if (problem) return { tone: 'bad', text: problem };
  if (node.inputNodeIds.some((id) => graphEditorStore.checks[id]?.tone !== 'ok')) {
    return { tone: 'warn', text: 'Blocked upstream' };
  }
  if (node.operation === 'toon-json' && nodes[node.inputNodeIds[0] ?? '']?.format !== 'toon') {
    return { tone: 'bad', text: 'Expected TOON' };
  }
  const error = node.operation ? null : sampleError(node, invalid);
  return error ? { tone: 'bad', text: error } : { tone: 'ok', text: '✓ Passed' };
}

export async function checkPaths(): Promise<void> {
  const draft = graphEditorStore.draft;
  if (!draft || graphEditorStore.checking) return;
  invalidateChecks();
  const operation = checkOperation;
  graphEditorStore.checking = true;
  const nodes = Object.fromEntries(draft.nodes.map((node) => [node.id, node]));
  const source = draft.nodes.find(isDocumentSource);
  const samples = draft.nodes.filter((node) => node.format === 'toon');
  try {
    const invalid = await checkToonSamples(samples.map((node) => [node.id, sampleFor(node)]));
    if (operation !== checkOperation) return;
    for (const id of layeredLayout(draft.nodes).flat()) {
      const node = nodes[id];
      if (node) graphEditorStore.checks[id] = nodeCheck(node, nodes, invalid, source);
    }
    const passed = Object.values(graphEditorStore.checks).filter(
      (check) => check.tone === 'ok'
    ).length;
    graphEditorStore.checkMessage = passed + ' / ' + draft.nodes.length + ' passed';
    const first = draft.nodes.find((node) => graphEditorStore.checks[node.id]?.tone === 'bad');
    if (first) selectGraphNode(first.id);
  } catch {
    if (operation === checkOperation)
      graphEditorStore.checkMessage = 'Could not check TOON samples.';
  } finally {
    if (operation === checkOperation) graphEditorStore.checking = false;
  }
}
