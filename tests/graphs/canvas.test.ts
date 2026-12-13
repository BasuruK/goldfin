import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
  connectNodes,
  connectionRefusal,
  disconnectEdge,
  removeNodeFromGraph
} from '../../src/lib/graph-connection.ts';
import type { GraphNode } from '../../src/lib/graph-model.ts';

const source: GraphNode = {
  id: 'extract',
  name: 'Extract',
  connectorId: 'llm',
  modelId: 'model',
  promptId: 'prompt',
  inputNodeIds: [],
  format: 'toon'
};
const convert: GraphNode = {
  id: 'convert',
  name: 'Convert',
  connectorId: '',
  modelId: '',
  promptId: '',
  inputNodeIds: [],
  operation: 'toon-json'
};
const display: GraphNode = { ...convert, id: 'display', name: 'Result', operation: 'display' };
const connector = () => undefined;

test('a Convert node needs TOON and operation nodes accept one input', () => {
  assert.equal(connectionRefusal([source, convert], 'extract', 'convert', connector), null);
  assert.equal(
    connectionRefusal([{ ...source, format: 'json' }, convert], 'extract', 'convert', connector),
    'Choose an LLM with TOON output.'
  );
  assert.equal(
    connectionRefusal([source, convert, display], 'display', 'convert', connector),
    'Display has no output.'
  );
  assert.equal(
    connectionRefusal(
      [source, convert, { ...display, inputNodeIds: ['convert'] }],
      'extract',
      'display',
      connector
    ),
    'Remove the current input first.'
  );
  assert.equal(connectionRefusal([source, display], 'extract', 'display', connector), null);
  assert.equal(
    connectionRefusal([source, display], 'missing', 'display', connector),
    'Invalid Workflow.'
  );
  assert.equal(
    connectionRefusal([source, display], 'display', 'extract', connector),
    'Display has no output.'
  );
});

test('removing edges keeps other port choices and clears the final stale port', () => {
  const ports = { source: 'right', target: 'left' } as const;
  const other = { ...source, id: 'other' };
  let nodes = connectNodes([source, other, convert], 'extract', 'convert', ports);
  nodes = connectNodes(nodes, 'other', 'convert', { source: 'top', target: 'bottom' });
  assert.deepEqual(nodes[2]?.ports, { extract: ports, other: { source: 'top', target: 'bottom' } });
  assert.deepEqual(nodes[2]?.inputNodeIds, ['extract', 'other']);
  nodes = removeNodeFromGraph(nodes, 'other');
  assert.deepEqual(nodes[1]?.ports, { extract: ports });
  nodes = disconnectEdge(nodes, 'extract', 'convert');
  assert.deepEqual(nodes, [source, convert]);
});
