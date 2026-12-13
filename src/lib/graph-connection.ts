import type { ConnectorWithKind } from './connector-kind.ts';
import type { GraphNode, Ports } from './graph-model.ts';
import { detectCycle, nodeKindForConnector } from './graph-model.ts';

function operationRefusal(source: GraphNode, target: GraphNode): string | null {
  if (source.operation === 'display') return 'Display has no output.';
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
  const refusal = operationRefusal(source, target);
  if (refusal) return refusal;
  const targetRole = nodeKindForConnector(connectorById(target.connectorId));
  if (targetRole === 'document') return 'OCR nodes cannot take upstream inputs.';
  if (!targetRole && !target.operation) return 'Invalid Workflow.';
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
