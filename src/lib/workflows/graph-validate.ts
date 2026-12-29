import { isDocumentSource, sourceInputError } from '../graph-connection.ts';
import type { ConnectorWithKind } from '../connector-kind.ts';
import {
  detectCycle,
  GRAPH_NAME_MAX_RUNES,
  nodeKindForConnector,
  type GraphNode
} from '../graph-model.ts';
import { datasetSettings } from './draft.ts';

function connectorShowsModels(providerType: string): boolean {
  return (
    providerType === 'openai' ||
    providerType === 'openai_compatible' ||
    providerType === 'azure_foundry'
  );
}

export type GraphValidation = { kind: 'valid' } | { kind: 'invalid'; message: string };

function normalizeInputs(inputs: readonly string[]): string[] {
  return inputs.map((id) => id.trim()).filter((id) => id !== '');
}

function validateWorkflowName(name: string): GraphValidation | null {
  const trimmed = name.trim();
  if (!trimmed) return { kind: 'invalid', message: 'Enter a Workflow name before saving.' };
  if ([...trimmed].length > GRAPH_NAME_MAX_RUNES) {
    return {
      kind: 'invalid',
      message: `Workflow name must be ${GRAPH_NAME_MAX_RUNES} characters or fewer.`
    };
  }
  return null;
}

function validateDocumentNode(
  nodeName: string,
  node: GraphNode,
  provider: string
): GraphValidation | null {
  if (node.promptId.trim()) return { kind: 'invalid', message: 'Invalid Workflow.' };
  if (connectorShowsModels(provider) && !node.modelId.trim()) {
    return { kind: 'invalid', message: `Choose a model for ${nodeName}.` };
  }
  if (!connectorShowsModels(provider) && node.modelId.trim()) {
    return { kind: 'invalid', message: 'Invalid Workflow.' };
  }
  return null;
}

function validateLlmNode(
  nodeName: string,
  node: GraphNode,
  nodeIds: Record<string, true>
): GraphValidation | null {
  if (!node.promptId.trim())
    return { kind: 'invalid', message: `Choose a Prompt for ${nodeName}.` };
  if (!node.modelId.trim()) return { kind: 'invalid', message: `Choose a model for ${nodeName}.` };
  const inputs = normalizeInputs(node.inputNodeIds);
  if (inputs.length === 0)
    return { kind: 'invalid', message: `${nodeName} needs at least one upstream input.` };
  const missing = inputs.some((fromId) => !nodeIds[fromId]);
  if (missing) return { kind: 'invalid', message: 'Invalid Workflow.' };
  return null;
}

function hasStrayDatasetSettings(node: GraphNode): boolean {
  const { datasetId, failOnRateLimit } = datasetSettings(node);
  return node.operation !== 'dataset' && Boolean(datasetId || failOnRateLimit);
}

function validateSingleNode(
  node: GraphNode,
  nodeIds: Record<string, true>,
  names: Record<string, true>,
  connectorById: (connectorId: string) => ConnectorWithKind | undefined,
  source: GraphNode | undefined
): GraphValidation | null {
  const nodeName = node.name.trim();
  if (!nodeName) return { kind: 'invalid', message: 'Every node needs a name.' };
  if (names[nodeName])
    return { kind: 'invalid', message: 'Node names must be unique within a Workflow.' };
  names[nodeName] = true;
  if (hasStrayDatasetSettings(node)) return { kind: 'invalid', message: 'Invalid Workflow.' };
  const connector = connectorById(node.connectorId);
  const problem = sourceInputError(source, node, connector);
  if (problem) return { kind: 'invalid', message: problem };
  if (isDocumentSource(node)) return null;
  if (node.operation) {
    return node.inputNodeIds.length === 1
      ? null
      : { kind: 'invalid', message: nodeName + ' needs one input.' };
  }
  return validateConnectorNode(node, nodeName, connector, nodeIds, source);
}

function validateConnectorNode(
  node: GraphNode,
  nodeName: string,
  connector: ConnectorWithKind | undefined,
  nodeIds: Record<string, true>,
  source: GraphNode | undefined
): GraphValidation | null {
  if (!node.connectorId.trim())
    return { kind: 'invalid', message: 'Every node needs a Connector.' };
  if (!connector) return { kind: 'invalid', message: 'Every node needs a saved Connector.' };
  const kind = nodeKindForConnector(connector);
  if (!kind) return { kind: 'invalid', message: 'Invalid Workflow.' };
  if (kind === 'document') {
    if (!source && normalizeInputs(node.inputNodeIds).length > 0) {
      return { kind: 'invalid', message: 'OCR nodes cannot take upstream inputs.' };
    }
    return validateDocumentNode(nodeName, node, connector.providerType);
  }
  return validateLlmNode(nodeName, node, nodeIds);
}

export function validateWorkflowGraph(
  name: string,
  nodes: readonly GraphNode[],
  connectorById: (connectorId: string) => ConnectorWithKind | undefined
): GraphValidation {
  const nameError = validateWorkflowName(name);
  if (nameError) return nameError;
  const nodeIds = Object.fromEntries(nodes.map((node) => [node.id, true as const]));
  const names: Record<string, true> = {};
  const source = nodes.find(isDocumentSource);
  const byId = new Map(nodes.map((node) => [node.id, node]));
  for (const node of nodes) {
    const nodeError = validateSingleNode(node, nodeIds, names, connectorById, source);
    if (nodeError) return nodeError;
    if (node.operation === 'toon-json' && byId.get(node.inputNodeIds[0] ?? '')?.format !== 'toon') {
      return { kind: 'invalid', message: node.name + ' requires TOON output.' };
    }
    if (node.inputNodeIds.some((id) => byId.get(id)?.operation === 'display')) {
      return { kind: 'invalid', message: 'Display has no output.' };
    }
  }
  const cycle = detectCycle(nodes);
  if (cycle) return { kind: 'invalid', message: cycle };
  return { kind: 'valid' };
}

export function sinkNodeIds(
  nodes: readonly Pick<GraphNode, 'id' | 'inputNodeIds'>[]
): Record<string, true> {
  const referenced: Record<string, true> = {};
  for (const node of nodes) {
    for (const id of normalizeInputs(node.inputNodeIds)) referenced[id] = true;
  }
  const sinks: Record<string, true> = {};
  for (const node of nodes) {
    if (!referenced[node.id]) sinks[node.id] = true;
  }
  return sinks;
}
