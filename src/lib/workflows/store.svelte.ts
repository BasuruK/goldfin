import { listConnectors, type SavedConnector } from '../connectors/api.ts';
import type { DatasetDocument } from '../datasets/api.ts';
import { isDocumentSource } from '../graph-connection.ts';
import { listPrompts, type SavedPrompt } from '../prompts/api.ts';
import { ApiError } from '../request-core.ts';
import {
  getSavedWorkflow,
  draftFromSaved,
  nodeKindForConnector,
  runWorkflowProbe,
  getSavedProbe,
  type SavedProbe,
  type LinkedWorkflow,
  type WorkflowNodeDraft,
  type WorkflowProbeResult
} from './api.ts';
import type { WorkflowDraft } from './draft.ts';
import { sinkNodeIds } from './graph.ts';
import {
  loadPricing,
  probeFingerprint as buildProbeFingerprint,
  savePricing,
  savedProbeStale,
  type ModelPricing
} from './probe-view.ts';

export interface WorkflowStoreState {
  listState: 'idle' | 'loading' | 'loaded' | 'failed';
  listError: string;
  connectors: SavedConnector[];
  prompts: SavedPrompt[];
  draft: (WorkflowDraft & Pick<LinkedWorkflow, 'graphId' | 'graphName'>) | null;
  /** An upload, or a Document stored in the Dataset the graph starts from. */
  probeDocument: File | DatasetDocument | null;
  probeError: string;
  probeBusy: boolean;
  probeResult: WorkflowProbeResult | null;
  probeSinkIds: Record<string, true>;
  selectedNodeId: string | null;
  pricing: Record<string, ModelPricing>;
  probeFingerprint: string | null;
  probeStartedAt: number | null;
  probeWallMs: number | null;
  probeFinishedAt: number | null;
  /** The restored Probe as the API returned it; null once another result replaces it. */
  savedProbe: SavedProbe | null;
  outputView: 'tree' | 'text';
  resultTab: 'output' | 'input';
}

export const workflowStore = $state<WorkflowStoreState>({
  listState: 'idle',
  listError: '',
  connectors: [],
  prompts: [],
  draft: null,
  probeDocument: null,
  probeError: '',
  probeBusy: false,
  probeResult: null,
  probeSinkIds: {},
  selectedNodeId: null,
  pricing: {},
  probeFingerprint: null,
  probeStartedAt: null,
  probeWallMs: null,
  probeFinishedAt: null,
  savedProbe: null,
  outputView: 'tree',
  resultTab: 'output'
});

let listOperation = 0;
let probeOperation = 0;
let probeAbort: AbortController | null = null;
/** Bumped by anything that makes a pending saved-Probe response unwanted. */
let restoreOperation = 0;

function connectorById(id: string): SavedConnector | undefined {
  return workflowStore.connectors.find((connector) => connector.id === id);
}

function cancelProbe(): void {
  probeOperation += 1;
  restoreOperation += 1;
  probeAbort?.abort();
  probeAbort = null;
  workflowStore.probeBusy = false;
}

function clearProbeState(): void {
  workflowStore.probeResult = null;
  workflowStore.probeError = '';
  workflowStore.probeSinkIds = {};
  workflowStore.probeFingerprint = null;
  workflowStore.probeWallMs = null;
  workflowStore.probeFinishedAt = null;
  workflowStore.savedProbe = null;
}

export function chooseDocument(file: File | DatasetDocument | null) {
  restoreOperation += 1;
  clearProbeState();
  workflowStore.probeDocument = file;
}

/** Where a graph takes its Document from: an upload, or one Dataset. */
function documentSource(nodes: WorkflowNodeDraft[]): string {
  const dataset = nodes.find((node) => node.operation === 'dataset');
  return dataset ? `dataset:${dataset.datasetId ?? ''}` : 'upload';
}

function defaultSelectedNode(nodes: WorkflowNodeDraft[]): string | null {
  const llm = nodes.find((node) => {
    const connector = connectorById(node.connectorId);
    return connector && nodeKindForConnector(connector) === 'llm';
  });
  return llm?.id ?? nodes.find((node) => !isDocumentSource(node))?.id ?? nodes[0]?.id ?? null;
}

function showWorkflow(saved: LinkedWorkflow) {
  const nodes = draftFromSaved(saved);
  workflowStore.draft = {
    workflowId: saved.id,
    name: saved.name,
    graphName: saved.graphName,
    graphId: saved.graphId,
    nodes
  };
  workflowStore.selectedNodeId = defaultSelectedNode(nodes);
}

export async function loadWorkflowPage(id: string | null): Promise<void> {
  const operation = ++listOperation;
  cancelProbe();
  chooseDocument(null);
  workflowStore.draft = null;
  if (!id) {
    workflowStore.listError = 'This link does not name a Workflow.';
    workflowStore.listState = 'failed';
    return;
  }
  workflowStore.listState = 'loading';
  workflowStore.listError = '';
  try {
    const [saved, connectors, prompts] = await Promise.all([
      getSavedWorkflow(id),
      listConnectors(),
      listPrompts()
    ]);
    if (operation !== listOperation) return;
    workflowStore.connectors = connectors;
    workflowStore.prompts = prompts;
    workflowStore.listState = 'loaded';
    workflowStore.pricing = loadPricing();
    showWorkflow(saved);
    void restoreProbe(saved.id);
  } catch (error) {
    if (operation !== listOperation) return;
    workflowStore.listState = 'failed';
    workflowStore.listError =
      error instanceof ApiError ? error.message : 'Could not load Workflows. Try again.';
  }
}

async function restoreProbe(workflowId: string): Promise<void> {
  const operation = restoreOperation;
  let saved: SavedProbe | null;
  try {
    saved = await getSavedProbe(workflowId);
  } catch {
    return; // The Workflow stays usable with the empty state.
  }
  if (!saved || operation !== restoreOperation) return;
  workflowStore.savedProbe = saved;
  workflowStore.probeResult = { workflowId: saved.workflowId, nodes: saved.nodes, saved: true };
  workflowStore.probeSinkIds = sinkNodeIds(saved.graphNodes);
  workflowStore.probeWallMs = saved.durationMs;
  workflowStore.probeFinishedAt = saved.finishedAt;
}

export function disposeWorkflowsPage(): void {
  listOperation += 1;
  cancelProbe();
  chooseDocument(null);
  workflowStore.draft = null;
  workflowStore.listState = 'idle';
}

export function stopWorkflowProbe(): void {
  if (!workflowStore.probeBusy) return;
  cancelProbe();
}

function promptVersionIdsAtProbe(): Record<string, number> {
  const ids: Record<string, number> = {};
  for (const node of workflowStore.draft?.nodes ?? []) {
    if (!node.promptId) continue;
    const prompt = workflowStore.prompts.find((p) => p.id === node.promptId);
    if (prompt?.latestVersion) ids[node.promptId] = prompt.latestVersion.version;
  }
  return ids;
}

function mapProbeError(error: unknown): string {
  return error instanceof ApiError ? error.message : 'Could not run the Workflow Probe. Try again.';
}

// eslint-disable-next-line complexity -- probe lifecycle + stale result handling
export async function runProbe(): Promise<void> {
  const draft = workflowStore.draft;
  const file = workflowStore.probeDocument;
  if (!draft?.workflowId || !file || workflowStore.probeBusy) return;

  cancelProbe();
  const operation = ++probeOperation;
  const controller = new AbortController();
  probeAbort = controller;
  workflowStore.probeBusy = true;
  workflowStore.probeError = '';
  const wallStart = performance.now();
  workflowStore.probeStartedAt = wallStart;
  try {
    const saved = await getSavedWorkflow(draft.workflowId);
    if (operation !== probeOperation) return;
    const current = { ...draft, name: saved.name, nodes: draftFromSaved(saved) };
    const fingerprint = buildProbeFingerprint(current, promptVersionIdsAtProbe());
    if (fingerprint !== buildProbeFingerprint(draft, promptVersionIdsAtProbe())) {
      clearProbeState();
      // A chosen Document means nothing once the graph takes its Document from somewhere else.
      if (documentSource(draft.nodes) !== documentSource(current.nodes)) {
        workflowStore.probeDocument = null;
      }
      showWorkflow(saved);
      throw new ApiError(
        'rejected',
        'The linked Node Graph changed. Review it before running again.'
      );
    }
    const result = await runWorkflowProbe(saved.id, file, saved.nodes.length, controller.signal);
    if (operation !== probeOperation) return;
    workflowStore.savedProbe = null;
    workflowStore.probeResult = result;
    workflowStore.probeFingerprint = fingerprint;
    workflowStore.probeSinkIds = sinkNodeIds(draft.nodes);
    workflowStore.probeWallMs = Math.round(performance.now() - wallStart);
    workflowStore.probeFinishedAt = Date.now();
  } catch (error) {
    if (operation !== probeOperation) return;
    if (error instanceof DOMException && error.name === 'AbortError') {
      throw new Error('Probe stopped.');
    }
    workflowStore.probeError = mapProbeError(error);
    throw error instanceof Error ? error : new Error(mapProbeError(error));
  } finally {
    if (operation === probeOperation) {
      workflowStore.probeBusy = false;
      workflowStore.probeStartedAt = null;
      probeAbort = null;
    }
  }
}

export function selectNode(nodeId: string): void {
  workflowStore.selectedNodeId = nodeId;
}

export function setModelPrice(key: string, field: 'input' | 'output', raw: string): void {
  const value = raw.trim() === '' ? null : Number(raw);
  const current = workflowStore.pricing[key] ?? { input: null, output: null };
  const nextPrice: ModelPricing = {
    input: field === 'input' ? (Number.isFinite(value) ? value : null) : current.input,
    output: field === 'output' ? (Number.isFinite(value) ? value : null) : current.output
  };
  workflowStore.pricing = { ...workflowStore.pricing, [key]: nextPrice };
  savePricing(workflowStore.pricing);
}

export function probeStale(): boolean {
  const draft = workflowStore.draft;
  if (!draft || !workflowStore.probeResult) return false;
  const versions = promptVersionIdsAtProbe();
  if (workflowStore.savedProbe) return savedProbeStale(draft, workflowStore.savedProbe, versions);
  if (!workflowStore.probeFingerprint) return false;
  return buildProbeFingerprint(draft, versions) !== workflowStore.probeFingerprint;
}

export function nodeLabel(nodeId: string): string {
  const draft = workflowStore.draft;
  const node = draft?.nodes.find((entry) => entry.id === nodeId);
  return node?.name.trim() || nodeId;
}
