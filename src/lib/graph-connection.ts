import type { ConnectorWithKind } from './connector-kind.ts';
import type { GraphNode } from './graph-model.ts';
import { detectCycle, nodeKindForConnector } from './graph-model.ts';

/** Why a connection cannot be made, or null when it is allowed. */
export function connectionRefusal(
  nodes: readonly GraphNode[],
  sourceId: string,
  targetId: string,
  connectorById: (connectorId: string) => ConnectorWithKind | undefined
): string | null {
  if (sourceId === targetId) return 'A node cannot connect to itself.';
  const byId = Object.fromEntries(nodes.map(node => [node.id, node]));
  const target = byId[targetId];
  if (!target || !byId[sourceId]) return 'Invalid Workflow.';
  const targetRole = nodeKindForConnector(connectorById(target.connectorId));
  if (targetRole === 'document') return 'OCR nodes cannot take upstream inputs.';
  if (!targetRole) return 'Invalid Workflow.';
  if (target.inputNodeIds.includes(sourceId)) return 'This connection already exists.';
  const next = connectNodes(nodes, sourceId, targetId);
  return detectCycle(next);
}

/** Appends an upstream input on the target in connection order. */
export function connectNodes(nodes: readonly GraphNode[], sourceId: string, targetId: string): GraphNode[] {
  return nodes.map(node => {
    if (node.id !== targetId || node.inputNodeIds.includes(sourceId)) return node;
    return { ...node, inputNodeIds: [...node.inputNodeIds, sourceId] };
  });
}

/** Removes one edge from the target's input list. */
export function disconnectEdge(nodes: readonly GraphNode[], sourceId: string, targetId: string): GraphNode[] {
  return nodes.map(node => {
    if (node.id !== targetId) return node;
    return { ...node, inputNodeIds: node.inputNodeIds.filter(id => id !== sourceId) };
  });
}

/** Drops a node and every downstream reference to it. */
export function removeNodeFromGraph(nodes: readonly GraphNode[], nodeId: string): GraphNode[] {
  return nodes
    .filter(node => node.id !== nodeId)
    .map(node => ({
      ...node,
      inputNodeIds: node.inputNodeIds.filter(id => id !== nodeId)
    }));
}