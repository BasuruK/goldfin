import type { GraphNode } from '../graph-model.ts';

export interface WorkflowDraft {
  workflowId: string | null;
  name: string;
  nodes: GraphNode[];
}

export function draftFingerprint(draft: WorkflowDraft): string {
  return JSON.stringify({
    name: draft.name.trim(),
    nodes: draft.nodes.map(node => ({
      id: node.id,
      name: node.name.trim(),
      connectorId: node.connectorId,
      modelId: node.modelId.trim(),
      promptId: node.promptId.trim(),
      inputNodeIds: [...node.inputNodeIds],
      ...(node.position ? { position: { x: node.position.x, y: node.position.y } } : {})
    }))
  });
}

export function isAutoDefaultNodeName(name: string): boolean {
  return /^Node(?: \d+)?$/.test(name.trim());
}