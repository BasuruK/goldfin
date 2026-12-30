import type { GraphNode, NodeSettings } from '../graph-model.ts';

export interface WorkflowDraft {
  workflowId: string | null;
  name: string;
  nodes: GraphNode[];
}

/** The Dataset node settings as the server stores them: an empty value is left out. */
export function datasetSettings({ datasetId, failOnRateLimit }: NodeSettings) {
  return {
    datasetId: datasetId?.trim() || undefined,
    failOnRateLimit: failOnRateLimit || undefined
  };
}

export function draftFingerprint(draft: WorkflowDraft): string {
  return JSON.stringify({
    name: draft.name.trim(),
    // Rebuilt at the end so an unset Dataset setting reads the same as one never written.
    nodes: draft.nodes.map(({ datasetId, failOnRateLimit, ...node }) => ({
      ...node,
      name: node.name.trim(),
      connectorId: node.connectorId,
      modelId: node.modelId.trim(),
      promptId: node.promptId.trim(),
      inputNodeIds: [...node.inputNodeIds],
      ...(node.position ? { position: { x: node.position.x, y: node.position.y } } : {}),
      ...datasetSettings({ datasetId, failOnRateLimit })
    }))
  });
}

export function isAutoDefaultNodeName(name: string): boolean {
  return /^Node(?: \d+)?$/.test(name.trim());
}
