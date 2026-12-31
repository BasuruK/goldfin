/**
 * Workflow API client (ADR 0014). Saves are synchronous; Probe runs may take minutes.
 */

import {
  isSide,
  type GraphNode,
  type GraphPosition,
  type NodeSettings,
  type Ports
} from '../graph-model.ts';
import { parseUsage, type LlmUsage } from '../llm/api.ts';
import {
  ApiError,
  fetchApiRequest,
  isJsonRecord,
  malformed,
  requestJson,
  requestNoContent
} from '../request-core.ts';
import { datasetSettings } from './draft.ts';

const WORKFLOWS_PATH = '/api/v1/workflows';
const SAVED_WORKFLOWS_PATH = '/api/v1/saved-workflows';
const REJECTED = 'The Workflow was rejected.';
const PROBE_REJECTED = 'Invalid Workflow Probe request.';

/** Route processing budget scales with node count; mirrors internal/probe/workflow.go. */
const PROBE_PER_NODE_MS = 5 * 60 * 1000 + 3 * 60 * 1000 + 1_000;
const PROBE_BASE_MS = 35_000;

/** A node being edited: the shared graph node, so every surface agrees on its shape. */
export type WorkflowNodeDraft = GraphNode;

interface SavedWorkflowNode extends NodeSettings {
  id: string;
  name: string;
  connectorId: string;
  modelId?: string;
  promptId?: string;
  inputNodeIds: string[];
  position?: GraphPosition;
}

export interface SavedWorkflow {
  id: string;
  name: string;
  /** The folder colour the operator picked; absent means the list position picks it. */
  color?: string;
  nodes: SavedWorkflowNode[];
  createdAt: string;
  updatedAt: string;
}

export interface WorkflowProbeNode {
  nodeId: string;
  nodeName: string;
  kind: string;
  modelId?: string;
  promptVersion?: number;
  status: 'completed' | 'incomplete' | 'failed';
  stopReason?: string;
  text?: string;
  durationMs: number;
  error?: string;
  usage?: LlmUsage;
}

export interface WorkflowProbeResult {
  workflowId: string;
  nodes: WorkflowProbeNode[];
  /** False when the API ran the Probe but could not keep it. */
  saved: boolean;
}

export { badgeForConnector, nodeKindForConnector } from '../graph-model.ts';
export { draftFingerprint, isAutoDefaultNodeName, type WorkflowDraft } from './draft.ts';
export { sinkNodeIds, validateWorkflowGraph } from './graph.ts';

/** The latest Probe kept for a saved Workflow. */
export interface SavedProbe {
  workflowId: string;
  workflowName: string;
  graphNodes: SavedWorkflow['nodes'];
  nodes: WorkflowProbeNode[];
  documentName: string;
  documentSize: number;
  durationMs: number;
  finishedAt: number;
}

export function connectorShowsModels(providerType: string): boolean {
  return (
    providerType === 'openai' ||
    providerType === 'openai_compatible' ||
    providerType === 'azure_foundry'
  );
}

function parseInputIds(value: unknown): string[] {
  if (value === undefined) return [];
  if (!Array.isArray(value) || !value.every((item) => typeof item === 'string')) throw malformed();
  return value;
}

function optionalId(value: unknown): string | undefined {
  return typeof value === 'string' && value ? value : undefined;
}

function parsePosition(value: unknown): GraphPosition | undefined {
  if (value === undefined || value === null) return undefined;
  if (!isJsonRecord(value)) throw malformed();
  const { x, y } = value;
  if (typeof x !== 'number' || typeof y !== 'number' || !Number.isFinite(x) || !Number.isFinite(y))
    throw malformed();
  return { x, y };
}

function parsePorts(raw: unknown): Record<string, Ports> {
  if (!isJsonRecord(raw)) throw malformed();
  return Object.fromEntries(
    Object.entries(raw).map(([key, pair]) => {
      if (!isJsonRecord(pair) || !isSide(pair.source) || !isSide(pair.target)) throw malformed();
      return [key, { source: pair.source, target: pair.target }];
    })
  );
}

function parseFormat(value: unknown) {
  if (value !== 'toon' && value !== 'json' && value !== 'text') throw malformed();
  return value;
}

function parseOperation(value: unknown) {
  if (value !== 'toon-json' && value !== 'display' && value !== 'file' && value !== 'dataset')
    throw malformed();
  return value;
}

function parseDatasetSettings({ datasetId, failOnRateLimit }: Record<string, unknown>) {
  const settings: Pick<NodeSettings, 'datasetId' | 'failOnRateLimit'> = {};
  if (datasetId !== undefined) {
    if (typeof datasetId !== 'string') throw malformed();
    settings.datasetId = datasetId;
  }
  if (failOnRateLimit !== undefined) {
    if (typeof failOnRateLimit !== 'boolean') throw malformed();
    settings.failOnRateLimit = failOnRateLimit;
  }
  return settings;
}

function parseSettings(raw: Record<string, unknown>): NodeSettings {
  const { operation, format, displayId, inactive, ports } = raw;
  const settings: NodeSettings = parseDatasetSettings(raw);
  if (operation !== undefined) {
    settings.operation = parseOperation(operation);
  }
  if (format !== undefined) settings.format = parseFormat(format);
  if (displayId !== undefined) settings.displayId = parseDisplayId(displayId);
  if (inactive !== undefined) {
    if (typeof inactive !== 'boolean') throw malformed();
    settings.inactive = inactive;
  }
  if (ports !== undefined) settings.ports = parsePorts(ports);
  return settings;
}

function parseDisplayId(value: unknown): number {
  if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < 1) throw malformed();
  return value;
}

function parseNode(value: unknown): SavedWorkflowNode {
  if (!isJsonRecord(value)) throw malformed();
  const { id, name, connectorId, modelId, promptId, inputNodeIds, position } = value;
  if (typeof id !== 'string' || typeof name !== 'string' || typeof connectorId !== 'string')
    throw malformed();
  const node: SavedWorkflowNode = {
    ...parseSettings(value),
    id,
    name,
    connectorId,
    inputNodeIds: parseInputIds(inputNodeIds)
  };
  const model = optionalId(modelId);
  const prompt = optionalId(promptId);
  const placed = parsePosition(position);
  if (model) node.modelId = model;
  if (prompt) node.promptId = prompt;
  if (placed) node.position = placed;
  return node;
}

function parseWorkflow(value: unknown): SavedWorkflow {
  if (!isJsonRecord(value)) throw malformed();
  const { id, name, color, nodes, createdAt, updatedAt } = value;
  if (
    typeof id !== 'string' ||
    typeof name !== 'string' ||
    typeof createdAt !== 'string' ||
    typeof updatedAt !== 'string'
  ) {
    throw malformed();
  }
  if (!Array.isArray(nodes) || (color !== undefined && typeof color !== 'string'))
    throw malformed();
  return {
    id,
    name,
    ...(typeof color === 'string' ? { color } : {}),
    createdAt,
    updatedAt,
    nodes: nodes.map(parseNode)
  };
}

function probeNodeCore(value: Record<string, unknown>): WorkflowProbeNode {
  const { nodeId, nodeName, kind, status, durationMs } = value;
  if (
    typeof nodeId !== 'string' ||
    typeof nodeName !== 'string' ||
    typeof kind !== 'string' ||
    typeof durationMs !== 'number' ||
    !Number.isFinite(durationMs)
  ) {
    throw malformed();
  }
  const normalized = status;
  if (normalized !== 'completed' && normalized !== 'incomplete' && normalized !== 'failed')
    throw malformed();
  return { nodeId, nodeName, kind, status: normalized, durationMs };
}

// eslint-disable-next-line complexity -- mirrors workflow probe node JSON
function parseProbeNode(value: unknown): WorkflowProbeNode {
  if (!isJsonRecord(value)) throw malformed();
  const item = probeNodeCore(value);
  const model = optionalId(value.modelId);
  if (model) item.modelId = model;
  if (typeof value.promptVersion === 'number') item.promptVersion = value.promptVersion;
  if (typeof value.stopReason === 'string' && value.stopReason) item.stopReason = value.stopReason;
  if (typeof value.text === 'string') item.text = value.text;
  if (typeof value.error === 'string' && value.error) item.error = value.error;
  if (value.usage !== undefined) {
    if (value.usage === null) return item;
    try {
      const usage = parseUsage(value.usage);
      if (usage) item.usage = usage;
    } catch {
      throw malformed();
    }
  }
  return item;
}

function workflowBody(name: string, nodes: readonly WorkflowNodeDraft[]): string {
  const payload = {
    name: name.trim(),
    nodes: nodes.map((node) => ({
      operation: node.operation,
      format: node.format,
      displayId: node.displayId,
      inactive: node.inactive,
      ports: node.ports,
      ...datasetSettings(node),
      id: node.id,
      name: node.name.trim(),
      connectorId: node.connectorId,
      ...(node.modelId.trim() ? { modelId: node.modelId.trim() } : {}),
      ...(node.promptId.trim() ? { promptId: node.promptId.trim() } : {}),
      inputNodeIds: node.inputNodeIds,
      ...(node.position ? { position: node.position } : {})
    }))
  };
  return JSON.stringify(payload);
}

function probeTimeoutMs(nodeCount: number): number {
  const count = Math.max(1, nodeCount);
  return PROBE_PER_NODE_MS * count + PROBE_BASE_MS;
}

export function draftFromSaved(workflow: Pick<SavedWorkflow, 'nodes'>): WorkflowNodeDraft[] {
  return workflow.nodes.map((node) => ({
    ...node,
    name: node.name,
    connectorId: node.connectorId,
    modelId: node.modelId ?? '',
    promptId: node.promptId ?? '',
    inputNodeIds: [...node.inputNodeIds],
    ...(node.position ? { position: { x: node.position.x, y: node.position.y } } : {})
  }));
}

export function createBlankNode(
  existingNames: readonly string[],
  connectorName: string
): WorkflowNodeDraft {
  const taken = new Set(existingNames);
  const base = connectorName.trim() || 'Node';
  let name = base;
  let suffix = 2;
  while (taken.has(name)) {
    name = `${base} ${suffix}`;
    suffix++;
  }
  return {
    id: crypto.randomUUID(),
    name,
    connectorId: '',
    modelId: '',
    promptId: '',
    inputNodeIds: []
  };
}

export async function listWorkflows(): Promise<SavedWorkflow[]> {
  const { workflows } = await requestJson(WORKFLOWS_PATH, REJECTED);
  if (!Array.isArray(workflows)) throw malformed();
  return workflows.map(parseWorkflow);
}

export async function getWorkflow(id: string): Promise<SavedWorkflow> {
  const record = await requestJson(`${WORKFLOWS_PATH}/${encodeURIComponent(id)}`, REJECTED);
  return parseWorkflow(record);
}

export async function createWorkflow(
  name: string,
  nodes: readonly WorkflowNodeDraft[]
): Promise<SavedWorkflow> {
  const record = await requestJson(WORKFLOWS_PATH, REJECTED, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json; charset=utf-8' },
    body: workflowBody(name, nodes)
  });
  return parseWorkflow(record);
}

export async function updateWorkflow(
  id: string,
  name: string,
  nodes: readonly WorkflowNodeDraft[]
): Promise<SavedWorkflow> {
  const record = await requestJson(`${WORKFLOWS_PATH}/${encodeURIComponent(id)}`, REJECTED, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json; charset=utf-8' },
    body: workflowBody(name, nodes)
  });
  return parseWorkflow(record);
}

/** Renames or recolours a saved Workflow; a field left out keeps its saved value. */
export async function patchWorkflow(
  id: string,
  patch: { name?: string; color?: string }
): Promise<SavedWorkflow> {
  const record = await requestJson(`${WORKFLOWS_PATH}/${encodeURIComponent(id)}`, REJECTED, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json; charset=utf-8' },
    body: JSON.stringify(patch)
  });
  return parseWorkflow(record);
}

export async function deleteWorkflow(id: string): Promise<void> {
  await requestNoContent(`${WORKFLOWS_PATH}/${encodeURIComponent(id)}`, REJECTED, {
    method: 'DELETE'
  });
}

export interface LinkedWorkflow extends SavedWorkflow {
  graphId: string;
  graphName: string;
}

function parseLinkedWorkflow(value: unknown): LinkedWorkflow {
  if (
    !isJsonRecord(value) ||
    typeof value.graphId !== 'string' ||
    !value.graphId ||
    typeof value.graphName !== 'string'
  )
    throw malformed();
  return { ...parseWorkflow(value), graphId: value.graphId, graphName: value.graphName };
}

export async function listSavedWorkflows(): Promise<LinkedWorkflow[]> {
  const { workflows } = await requestJson(SAVED_WORKFLOWS_PATH, REJECTED);
  if (!Array.isArray(workflows)) throw malformed();
  return workflows.map(parseLinkedWorkflow);
}

export async function getSavedWorkflow(id: string): Promise<LinkedWorkflow> {
  return parseLinkedWorkflow(
    await requestJson(`${SAVED_WORKFLOWS_PATH}/${encodeURIComponent(id)}`, REJECTED)
  );
}

export async function createSavedWorkflow(name: string, graphId: string): Promise<LinkedWorkflow> {
  return parseLinkedWorkflow(
    await requestJson(SAVED_WORKFLOWS_PATH, REJECTED, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name: name.trim(), graphId })
    })
  );
}

export async function patchSavedWorkflow(
  id: string,
  patch: { name?: string; color?: string }
): Promise<LinkedWorkflow> {
  return parseLinkedWorkflow(
    await requestJson(`${SAVED_WORKFLOWS_PATH}/${encodeURIComponent(id)}`, REJECTED, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(patch)
    })
  );
}

export async function deleteSavedWorkflow(id: string): Promise<void> {
  await requestNoContent(`${SAVED_WORKFLOWS_PATH}/${encodeURIComponent(id)}`, REJECTED, {
    method: 'DELETE'
  });
}

// eslint-disable-next-line complexity -- mirrors saved Probe JSON
function parseSavedProbe(value: unknown): SavedProbe {
  if (!isJsonRecord(value)) throw malformed();
  const { workflowId, workflowName, graphNodes, nodes, documentName, documentSize, durationMs } =
    value;
  const finishedAt = typeof value.finishedAt === 'string' ? Date.parse(value.finishedAt) : NaN;
  if (
    typeof workflowId !== 'string' ||
    typeof workflowName !== 'string' ||
    !Array.isArray(graphNodes) ||
    !Array.isArray(nodes) ||
    typeof documentName !== 'string' ||
    typeof documentSize !== 'number' ||
    typeof durationMs !== 'number' ||
    !Number.isFinite(documentSize) ||
    !Number.isFinite(durationMs) ||
    !Number.isFinite(finishedAt)
  ) {
    throw malformed();
  }
  return {
    workflowId,
    workflowName,
    graphNodes: graphNodes.map(parseNode),
    nodes: nodes.map(parseProbeNode),
    documentName,
    documentSize,
    durationMs,
    finishedAt
  };
}

export async function getSavedProbe(workflowId: string): Promise<SavedProbe | null> {
  const record = await requestJson(
    `${SAVED_WORKFLOWS_PATH}/${encodeURIComponent(workflowId)}/probe`,
    REJECTED
  );
  if (!isJsonRecord(record)) throw malformed();
  return record.probe === null ? null : parseSavedProbe(record.probe);
}

/** `document` is an upload, or a Document already stored in the Dataset the graph starts from. */
export async function runWorkflowProbe(
  workflowId: string,
  document: File | { id: string },
  nodeCount: number,
  signal?: AbortSignal
): Promise<WorkflowProbeResult> {
  const form = new FormData();
  if (document instanceof File) form.set('document', document, document.name);
  else form.set('documentId', document.id);
  const { record } = await fetchApiRequest({
    path: `${SAVED_WORKFLOWS_PATH}/${encodeURIComponent(workflowId)}/probe`,
    init: { method: 'POST', body: form, headers: { 'Goldfin-Node-Outputs': 'true' } },
    timeoutMs: probeTimeoutMs(nodeCount),
    callerSignal: signal,
    messages: {
      timeout: 'The Workflow Probe timed out.',
      unreachable: 'Could not reach the API. Check that Goldfin is running, then try again.',
      unavailable: 'Goldfin is unavailable right now. Try again.',
      rejected: PROBE_REJECTED
    },
    createError: (kind, message) =>
      new ApiError(
        kind === 'canceled' ? 'malformed' : kind === 'provider' ? 'unavailable' : kind,
        message
      ),
    httpTimeoutStatuses: true,
    statusMessage: (status) => {
      if (status === 408 || status === 504) return 'The Workflow Probe timed out.';
      if (status >= 500) return 'Goldfin is unavailable right now. Try again.';
      if (status === 413) return 'Request is too large.';
      if (status === 415)
        return 'Choose a PDF, JPEG or PNG. Use DOCX only with OCR, and UTF-8 text only with LLMs.';
      return PROBE_REJECTED;
    }
  });
  if (
    !isJsonRecord(record) ||
    typeof record.workflowId !== 'string' ||
    !Array.isArray(record.nodes) ||
    typeof record.saved !== 'boolean'
  ) {
    throw malformed();
  }
  return {
    workflowId: record.workflowId,
    nodes: record.nodes.map(parseProbeNode),
    saved: record.saved
  };
}
