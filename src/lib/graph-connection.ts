import { connectorKind, type ConnectorWithKind } from './connector-kind.ts';
import type { GraphNode, Ports } from './graph-model.ts';
import { detectCycle, nodeKindForConnector } from './graph-model.ts';

const FILE_SOURCE = 'File cannot take an input.';
const FILE_DESTINATION = 'File connects only to OCR or LLM nodes.';

/** With an explicit File source, every OCR must read that File directly. */
export function fileInputError(
  file: GraphNode | undefined,
  node: GraphNode,
  connector: ConnectorWithKind | undefined
): string | null {
  if (!file) return null;
  if (node.operation === 'file') return fileSourceError(file, node);
  const kind = connectorKind(connector);
  if (kind === 'llm') return null;
  const inputs = node.inputNodeIds.map((id) => id.trim()).filter(Boolean);
  if (kind === 'ocr') {
    return inputs.length === 1 && inputs[0] === file.id ? null : `Connect File to ${node.name}.`;
  }
  return kind === 'fused' || inputs.includes(file.id) ? FILE_DESTINATION : null;
}

function fileSourceError(file: GraphNode, node: GraphNode): string | null {
  if (node.id !== file.id) return 'Use only one File node.';
  if (node.connectorId || node.modelId || node.promptId || node.format) return 'Invalid Workflow.';
  return node.inputNodeIds.length ? FILE_SOURCE : null;
}

function targetRefusal(
  source: GraphNode,
  target: GraphNode,
  connector: ConnectorWithKind | undefined
): string | null {
  if (source.operation === 'display') return 'Display has no output.';
  if (target.operation === 'file') return FILE_SOURCE;
  if (source.operation === 'file') {
    const kind = connectorKind(connector);
    return kind === 'ocr' || kind === 'llm' ? null : FILE_DESTINATION;
  }
  const targetRole = nodeKindForConnector(connector);
  if (targetRole === 'document') return 'OCR nodes cannot take upstream inputs.';
  if (!targetRole && !target.operation) return 'Invalid Workflow.';
  return null;
}

function operationRefusal(source: GraphNode, target: GraphNode): string | null {
  if (target.operation && target.inputNodeIds.length) return 'Remove the current input first.';
  if (target.operation === 'toon-json' && source.format !== 'toon')
    return 'Choose an LLM with TOON output.';
  return null;
}

/** Why a connection cannot be made, or null when it is allowed. */
export function connectionRefusal(
  nodes: readonly GraphNode[],
  sourceId: string,
  targetId: string,
  connectorById: (connectorId: string) => ConnectorWithKind | undefined
): string | null {
  if (sourceId === targetId) return 'A node cannot connect to itself.';
  const byId = Object.fromEntries(nodes.map((node) => [node.id, node]));
  const target = byId[targetId];
  if (!target || !byId[sourceId]) return 'Invalid Workflow.';
  const source = byId[sourceId];
  const refusal =
    targetRefusal(source, target, connectorById(target.connectorId)) ??
    operationRefusal(source, target);
  if (refusal) return refusal;
  if (target.inputNodeIds.includes(sourceId)) return 'This connection already exists.';
  const next = connectNodes(nodes, sourceId, targetId);
  return detectCycle(next);
}

/** Appends an upstream input on the target in connection order. */
export function connectNodes(
  nodes: readonly GraphNode[],
  sourceId: string,
  targetId: string,
  ports?: Ports
): GraphNode[] {
  return nodes.map((node) => {
    if (node.id !== targetId || node.inputNodeIds.includes(sourceId)) return node;
    const next = { ...node, inputNodeIds: [...node.inputNodeIds, sourceId] };
    if (ports) next.ports = { ...node.ports, [sourceId]: ports };
    return next;
  });
}

function withoutInput(node: GraphNode, id: string): GraphNode {
  const next = { ...node, inputNodeIds: node.inputNodeIds.filter((input) => input !== id) };
  if (node.ports) {
    next.ports = { ...node.ports };
    delete next.ports[id];
    if (!Object.keys(next.ports).length) delete next.ports;
  }
  return next;
}

/** Removes one edge from the target's input list. */
export function disconnectEdge(
  nodes: readonly GraphNode[],
  sourceId: string,
  targetId: string
): GraphNode[] {
  return nodes.map((node) => {
    if (node.id !== targetId) return node;
    return withoutInput(node, sourceId);
  });
}

/** Drops a node and every downstream reference to it. */
export function removeNodeFromGraph(nodes: readonly GraphNode[], nodeId: string): GraphNode[] {
  return nodes.filter((node) => node.id !== nodeId).map((node) => withoutInput(node, nodeId));
}
