import { connectorKind, type ConnectorWithKind } from './connector-kind.ts';

/**
 * Graph model shared by every surface that draws or edits a Workflow graph.
 * A shared module sits below every surface and imports none.
 */

export interface GraphPosition {
  x: number;
  y: number;
}

export type PortSide = 'top' | 'right' | 'bottom' | 'left';
export type Ports = { source: PortSide; target: PortSide };
export interface NodeSettings {
  operation?: 'toon-json' | 'display' | 'file' | 'dataset';
  format?: 'text' | 'toon' | 'json';
  displayId?: number;
  inactive?: boolean;
  ports?: Record<string, Ports>;
  /** Dataset node only; absent or empty while no Dataset is picked. */
  datasetId?: string;
  /** Dataset node only; absent means retry on rate limits. */
  failOnRateLimit?: boolean;
}

export function operationLabel(node: NodeSettings): string | undefined {
  if (node.operation === 'file') return 'File';
  if (node.operation === 'dataset') return 'Dataset';
  if (node.operation === 'display') return 'Display #' + node.displayId;
  if (node.operation === 'toon-json') return 'TOON → JSON';
  return undefined;
}

export function isSide(value: unknown): value is PortSide {
  return value === 'left' || value === 'right' || value === 'top' || value === 'bottom';
}

/** One node of a Workflow graph as the client holds it. */
export interface GraphNode extends NodeSettings {
  id: string;
  name: string;
  connectorId: string;
  modelId: string;
  promptId: string;
  inputNodeIds: string[];
  position?: GraphPosition;
}

/** Tone of a node's Probe outcome chip. */
export type GraphNodeTone = 'ok' | 'warn' | 'bad' | 'muted';

export interface GraphNodeOutcome {
  tone: GraphNodeTone;
  text: string;
}

/** What one node card on the canvas shows and does. */
export type GraphNodeCardData = {
  remove?: () => void;
  onstatus?: (id: string) => void;
  onchoosefile?: () => void;
  detail: string;
  /** A Dataset node's chosen Dataset, once the Dataset list holds it. */
  dataset?: { name: string; count: string };
  nodeId: string;
  name: string;
  badge: string;
  sink: boolean;
  selected: boolean;
  outcome: GraphNodeOutcome | null;
  label: string;
  onselect: (nodeId: string) => void;
};

/** Longest Node Graph name the server accepts, in Unicode code points. */
export const GRAPH_NAME_MAX_RUNES = 80;

/** Role a Connector plays in a graph. */
export type GraphNodeKind = 'document' | 'llm';

export function nodeKindForConnector(
  connector: ConnectorWithKind | undefined
): GraphNodeKind | null {
  const kind = connectorKind(connector);
  if (kind === 'llm') return 'llm';
  if (kind === 'ocr' || kind === 'fused') return 'document';
  return null;
}

export function badgeForConnector(connector: ConnectorWithKind | undefined): string {
  switch (connectorKind(connector)) {
    case 'llm':
      return 'LLM';
    case 'ocr':
      return 'OCR';
    case 'fused':
      return 'REST';
    default:
      return 'Unset';
  }
}

export interface GraphEdge {
  id: string;
  source: string;
  target: string;
}

/** Canvas box the layered layout assumes for a node. */
export const GRAPH_NODE_WIDTH = 200;
export const GRAPH_NODE_HEIGHT = 96;

const LAYER_GAP = 56;
const NODE_GAP = 24;

function normalizeInputs(inputs: readonly string[]): string[] {
  return inputs.map((id) => id.trim()).filter((id) => id !== '');
}

function indexNodes(nodes: readonly GraphNode[]): Record<string, GraphNode> {
  return Object.fromEntries(nodes.map((node) => [node.id, node]));
}

function positionKey(position: GraphPosition): string {
  return `${position.x},${position.y}`;
}

function wireInputs(
  node: GraphNode,
  byId: Record<string, GraphNode>,
  inDegree: Record<string, number>,
  edges: Record<string, string[]>
): string | null {
  const seen: Record<string, true> = {};
  for (const fromId of normalizeInputs(node.inputNodeIds)) {
    if (fromId === node.id || !byId[fromId] || seen[fromId]) return 'Invalid Workflow.';
    seen[fromId] = true;
    inDegree[node.id] = (inDegree[node.id] ?? 0) + 1;
    edges[fromId]?.push(node.id);
  }
  return null;
}

function topoVisitCount(inDegree: Record<string, number>, edges: Record<string, string[]>): number {
  const queue = Object.keys(inDegree).filter((id) => inDegree[id] === 0);
  let visited = 0;
  while (queue.length > 0) {
    const id = queue.shift();
    if (id === undefined) break;
    visited++;
    for (const to of edges[id] ?? []) {
      inDegree[to] = (inDegree[to] ?? 0) - 1;
      if (inDegree[to] === 0) queue.push(to);
    }
  }
  return visited;
}

/** Returns a cycle message when the graph is not a DAG. */
export function detectCycle(nodes: readonly GraphNode[]): string | null {
  const byId = indexNodes(nodes);
  const inDegree: Record<string, number> = {};
  const edges: Record<string, string[]> = {};
  for (const node of nodes) {
    inDegree[node.id] = 0;
    edges[node.id] = [];
  }
  for (const node of nodes) {
    const wiring = wireInputs(node, byId, inDegree, edges);
    if (wiring) return wiring;
  }
  if (topoVisitCount(inDegree, edges) !== nodes.length)
    return 'This Workflow cannot contain cycles.';
  return null;
}

/** Topological layers for a graph laid out top to bottom (ids only). */
export function layeredLayout(nodes: readonly GraphNode[]): string[][] {
  const byId = indexNodes(nodes);
  const depth: Record<string, number> = {};
  const visit = (id: string, stack: Record<string, true>): number => {
    const cached = depth[id];
    if (cached !== undefined) return cached;
    if (stack[id]) return 0;
    stack[id] = true;
    const node = byId[id];
    const inputs = node ? normalizeInputs(node.inputNodeIds) : [];
    let level = 0;
    for (const fromId of inputs) {
      if (!byId[fromId]) continue;
      level = Math.max(level, visit(fromId, stack) + 1);
    }
    delete stack[id];
    depth[id] = level;
    return level;
  };
  for (const node of nodes) visit(node.id, {});
  const max = Math.max(0, ...Object.values(depth));
  const layers: string[][] = Array.from({ length: max + 1 }, () => []);
  for (const node of nodes) {
    const level = depth[node.id] ?? 0;
    layers[level]?.push(node.id);
  }
  for (const layer of layers) layer.sort((a, b) => a.localeCompare(b));
  return layers.filter((layer) => layer.length > 0);
}

function layeredPositions(nodes: readonly GraphNode[]): Record<string, GraphPosition> {
  const layout = layeredLayout(nodes);
  const rowWidths = layout.map(
    (layer) => layer.length * GRAPH_NODE_WIDTH + (layer.length - 1) * NODE_GAP
  );
  const widest = Math.max(GRAPH_NODE_WIDTH, ...rowWidths);
  const positions: Record<string, GraphPosition> = {};
  layout.forEach((layer, layerIndex) => {
    const rowWidth = rowWidths[layerIndex] ?? GRAPH_NODE_WIDTH;
    let x = Math.max(0, (widest - rowWidth) / 2);
    for (const id of layer) {
      positions[id] = { x, y: layerIndex * (GRAPH_NODE_HEIGHT + LAYER_GAP) };
      x += GRAPH_NODE_WIDTH + NODE_GAP;
    }
  });
  return positions;
}

/**
 * Where every node sits: its stored position when it has one, otherwise the
 * place the layered layout gives it.
 */
export function resolvePositions(nodes: readonly GraphNode[]): Record<string, GraphPosition> {
  const positions = layeredPositions(nodes);
  for (const node of nodes) {
    const { position } = node;
    if (position) positions[node.id] = { x: position.x, y: position.y };
  }
  return positions;
}

/** Fills in layered layout coordinates wherever position is missing. */
export function seedMissingPositions(nodes: readonly GraphNode[]): GraphNode[] {
  const positions = resolvePositions(nodes);
  const taken = new Set<string>();
  for (const node of nodes) {
    if (node.position) taken.add(positionKey(node.position));
  }
  return nodes.map((node) => {
    if (node.position) return node;
    let position = positions[node.id] ?? { x: 0, y: 0 };
    while (taken.has(positionKey(position))) {
      position = { x: position.x, y: position.y + GRAPH_NODE_HEIGHT + LAYER_GAP };
    }
    taken.add(positionKey(position));
    return { ...node, position };
  });
}

/** One edge per input, in each node's input order. */
export function graphEdges(nodes: readonly Pick<GraphNode, 'id' | 'inputNodeIds'>[]): GraphEdge[] {
  const ids = new Set(nodes.map((node) => node.id));
  const edges: GraphEdge[] = [];
  for (const node of nodes) {
    for (const fromId of normalizeInputs(node.inputNodeIds)) {
      if (!ids.has(fromId)) continue;
      // The id encodes the endpoint pair, so two edges can never join into one id.
      edges.push({ id: JSON.stringify([fromId, node.id]), source: fromId, target: node.id });
    }
  }
  return edges;
}
