import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import {
  connectNodes,
  connectionRefusal,
  disconnectEdge,
  removeNodeFromGraph
} from '../src/lib/graph-connection.ts';
import {
  detectCycle,
  graphEdges,
  layeredLayout,
  resolvePositions,
  seedMissingPositions,
  type GraphNode
} from '../src/lib/graph-model.ts';

const ocr: GraphNode = {
  id: 'ocr',
  name: 'OCR',
  connectorId: 'c-ocr',
  modelId: '',
  promptId: '',
  inputNodeIds: []
};

const llm: GraphNode = {
  id: 'llm',
  name: 'Extract',
  connectorId: 'c-llm',
  modelId: 'gpt-4o',
  promptId: 'p1',
  inputNodeIds: ['ocr']
};

describe('detectCycle', () => {
  it('accepts a linear graph', () => {
    assert.equal(detectCycle([ocr, llm]), null);
  });

  it('rejects a cycle between LLM nodes', () => {
    const a: GraphNode = { ...llm, id: 'a', name: 'A', inputNodeIds: ['b'] };
    const b: GraphNode = { ...llm, id: 'b', name: 'B', inputNodeIds: ['a'] };
    assert.match(detectCycle([ocr, a, b]) ?? '', /cycle/i);
  });

  it('rejects an input that names no node', () => {
    const orphan: GraphNode = { ...llm, id: 'x', name: 'X', inputNodeIds: ['missing'] };
    assert.equal(detectCycle([ocr, orphan]), 'Invalid Workflow.');
  });

  it('rejects a self edge', () => {
    const self: GraphNode = { ...llm, id: 'x', name: 'X', inputNodeIds: ['x'] };
    assert.equal(detectCycle([self]), 'Invalid Workflow.');
  });
});

describe('layeredLayout', () => {
  it('puts each node one layer below its inputs', () => {
    assert.deepEqual(layeredLayout([ocr, llm]), [['ocr'], ['llm']]);
  });

  it('sorts a layer by node id', () => {
    const second: GraphNode = { ...ocr, id: 'aaa', name: 'Other OCR' };
    assert.deepEqual(layeredLayout([ocr, second]), [['aaa', 'ocr']]);
  });

  it('returns no layers for an empty graph', () => {
    assert.deepEqual(layeredLayout([]), []);
  });
});

describe('resolvePositions', () => {
  it('lays out a graph that has no stored positions', () => {
    const positions = resolvePositions([ocr, llm]);
    assert.ok(positions.ocr);
    assert.ok(positions.llm);
    assert.ok(positions.ocr.y < positions.llm.y);
  });

  it('keeps stored positions', () => {
    const positioned: GraphNode[] = [
      { ...ocr, position: { x: 40, y: 120 } },
      { ...llm, position: { x: 320, y: 120 } }
    ];
    assert.deepEqual(resolvePositions(positioned), {
      ocr: { x: 40, y: 120 },
      llm: { x: 320, y: 120 }
    });
  });

  it('keeps a stored origin position', () => {
    const positioned: GraphNode[] = [{ ...ocr, position: { x: 0, y: 0 } }, llm];
    assert.deepEqual(resolvePositions(positioned).ocr, { x: 0, y: 0 });
  });

  it('keeps a stored position and lays out the nodes without one', () => {
    const mixed: GraphNode[] = [{ ...ocr, position: { x: 900, y: 900 } }, llm];
    const positions = resolvePositions(mixed);
    assert.deepEqual(positions.ocr, { x: 900, y: 900 });
    assert.deepEqual(positions.llm, resolvePositions([ocr, llm]).llm);
  });

  it('never places a node at a negative coordinate', () => {
    const wide: GraphNode[] = [ocr, { ...ocr, id: 'ocr2', name: 'OCR 2' }, llm];
    for (const position of Object.values(resolvePositions(wide))) {
      assert.ok(position.x >= 0 && position.y >= 0);
    }
  });
});

describe('seedMissingPositions', () => {
  it('adds layout coordinates only where position is absent', () => {
    const positioned: GraphNode[] = [{ ...ocr, position: { x: 5, y: 5 } }, llm];
    const seeded = seedMissingPositions(positioned);
    assert.deepEqual(seeded[0]?.position, { x: 5, y: 5 });
    assert.ok(seeded[1]?.position);
  });

  it('never seeds a node onto a position another node already holds', () => {
    // The stored position of `a` is the layered slot the layout would give `b`.
    const stored: GraphNode = { ...ocr, id: 'a', name: 'A', position: { x: 224, y: 0 } };
    const added: GraphNode = { ...ocr, id: 'b', name: 'B' };
    const seeded = seedMissingPositions([stored, added]);
    assert.deepEqual(seeded[0]?.position, { x: 224, y: 0 });
    assert.notDeepEqual(seeded[1]?.position, { x: 224, y: 0 });
  });

  it('gives every seeded node a distinct position', () => {
    const atOrigin: GraphNode = { ...ocr, id: 'z', name: 'Z', position: { x: 0, y: 0 } };
    const seeded = seedMissingPositions([atOrigin, { ...ocr, id: 'a', name: 'A' }, llm]);
    const keys = seeded.map(node => `${node.position?.x},${node.position?.y}`);
    assert.equal(new Set(keys).size, seeded.length);
  });

  it('places a new node off (0, 0) when its id sorts before an occupant there', () => {
    const atOrigin: GraphNode = { ...ocr, id: 'm', name: 'M', position: { x: 0, y: 0 } };
    const added: GraphNode = { ...ocr, id: 'a', name: 'A' };
    const seeded = seedMissingPositions([added, atOrigin]);
    assert.deepEqual(seeded.find(node => node.id === 'm')?.position, { x: 0, y: 0 });
    assert.notDeepEqual(seeded.find(node => node.id === 'a')?.position, { x: 0, y: 0 });
  });
});

describe('connectionRefusal', () => {
  const provider = (id: string) =>
    id === 'c-ocr' ? { providerType: 'azure_document_intelligence' } : id === 'c-llm' ? { providerType: 'azure_foundry', kind: 'llm' as const } : undefined;

  it('refuses wiring into an OCR node', () => {
    assert.match(connectionRefusal([ocr, llm], 'llm', 'ocr', provider) ?? '', /OCR nodes cannot/i);
  });

  it('refuses duplicate edges and self edges', () => {
    assert.match(connectionRefusal([ocr, llm], 'llm', 'llm', provider) ?? '', /cannot connect to itself/i);
    assert.equal(connectionRefusal([ocr, llm], 'ocr', 'llm', provider), 'This connection already exists.');
    const freshLlm: GraphNode = { ...llm, inputNodeIds: [] };
    assert.equal(connectionRefusal([ocr, freshLlm], 'ocr', 'llm', provider), null);
  });

  it('appends inputs in connection order and cascade-removes deleted nodes', () => {
    const second: GraphNode = { ...ocr, id: 'ocr2', name: 'OCR 2' };
    const fan: GraphNode = { ...llm, inputNodeIds: [] };
    let nodes = connectNodes([ocr, second, fan], 'ocr2', 'llm');
    nodes = connectNodes(nodes, 'ocr', 'llm');
    assert.deepEqual(nodes.find(node => node.id === 'llm')?.inputNodeIds, ['ocr2', 'ocr']);
    nodes = removeNodeFromGraph(nodes, 'ocr2');
    assert.deepEqual(nodes.find(node => node.id === 'llm')?.inputNodeIds, ['ocr']);
    nodes = disconnectEdge(nodes, 'ocr', 'llm');
    assert.deepEqual(nodes.find(node => node.id === 'llm')?.inputNodeIds, []);
  });
});

describe('graphEdges', () => {
  it('derives one edge per input, in input order', () => {
    const second: GraphNode = { ...ocr, id: 'ocr2', name: 'OCR 2' };
    const fanIn: GraphNode = { ...llm, inputNodeIds: ['ocr2', 'ocr'] };
    assert.deepEqual(graphEdges([ocr, second, fanIn]), [
      { id: JSON.stringify(['ocr2', 'llm']), source: 'ocr2', target: 'llm' },
      { id: JSON.stringify(['ocr', 'llm']), source: 'ocr', target: 'llm' }
    ]);
  });

  it('drops an input that names no node', () => {
    const orphan: GraphNode = { ...llm, inputNodeIds: ['ocr', 'missing'] };
    assert.deepEqual(graphEdges([ocr, orphan]), [
      { id: JSON.stringify(['ocr', 'llm']), source: 'ocr', target: 'llm' }
    ]);
  });

  it('gives distinct ids to edges whose endpoint names could join into one id', () => {
    const nodes: GraphNode[] = [
      { ...ocr, id: 'a', name: 'A' },
      { ...ocr, id: 'a--b', name: 'A B' },
      { ...ocr, id: 'b--c', name: 'B C', inputNodeIds: ['a'] },
      { ...ocr, id: 'c', name: 'C', inputNodeIds: ['a--b'] }
    ];
    const edges = graphEdges(nodes);
    assert.equal(edges.length, 2);
    assert.equal(new Set(edges.map(edge => edge.id)).size, 2);
  });

  it('returns no edges for an empty graph', () => {
    assert.deepEqual(graphEdges([]), []);
  });
});
