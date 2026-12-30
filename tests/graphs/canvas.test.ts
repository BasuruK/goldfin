import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
  connectNodes,
  connectionRefusal,
  disconnectEdge,
  keepSourceInput,
  removeNodeFromGraph
} from '../../src/lib/graph-connection.ts';
import { operationLabel, type GraphNode } from '../../src/lib/graph-model.ts';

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
  assert.deepEqual(nodes[2].inputNodeIds, ['extract', 'other']);
  nodes = removeNodeFromGraph(nodes, 'other');
  assert.deepEqual(nodes[1]?.ports, { extract: ports });
  nodes = disconnectEdge(nodes, 'extract', 'convert');
  assert.deepEqual(nodes, [source, convert]);
});

test('File can feed OCR and LLM nodes, accepts no input and cannot feed other operations', () => {
  const file: GraphNode = { ...convert, operation: 'file', id: 'input' };
  const ocr = { ...source, id: 'ocr', connectorId: 'ocr' };
  const rest = { ...source, id: 'rest', connectorId: 'rest' };
  const provider = (id: string) => {
    if (id === 'ocr') return { providerType: 'azure_document_intelligence' };
    if (id === 'llm') return { providerType: 'openai' };
    if (id === 'rest') return { providerType: 'web_request' };
    return undefined;
  };
  const nodes = [file, source, ocr, rest, display, convert];
  assert.equal(connectionRefusal(nodes, 'input', 'ocr', provider), null);
  assert.equal(connectionRefusal(nodes, 'input', 'extract', provider), null);
  assert.equal(
    connectionRefusal(nodes, 'extract', 'input', provider),
    'File cannot take an input.'
  );
  for (const target of ['display', 'convert', 'rest']) {
    assert.equal(
      connectionRefusal(nodes, 'input', target, provider),
      'File connects only to OCR or LLM nodes.'
    );
  }
  const wired = connectNodes(nodes, 'input', 'ocr');
  assert.equal(
    connectionRefusal(wired, 'input', 'ocr', provider),
    'This connection already exists.'
  );
  assert.equal(
    connectionRefusal(wired, 'extract', 'ocr', provider),
    'OCR nodes cannot take upstream inputs.'
  );
});

test('a Dataset node connects wherever a File node does and accepts no input', () => {
  const dataset: GraphNode = { ...convert, operation: 'dataset', id: 'ds' };
  const ocr = { ...source, id: 'ocr', connectorId: 'ocr' };
  const rest = { ...source, id: 'rest', connectorId: 'rest' };
  const provider = (id: string) => {
    if (id === 'ocr') return { providerType: 'azure_document_intelligence' };
    if (id === 'llm') return { providerType: 'openai' };
    if (id === 'rest') return { providerType: 'web_request' };
    return undefined;
  };
  const nodes = [dataset, source, ocr, rest, display, convert];
  assert.equal(connectionRefusal(nodes, 'ds', 'ocr', provider), null);
  assert.equal(connectionRefusal(nodes, 'ds', 'extract', provider), null);
  assert.equal(
    connectionRefusal(nodes, 'extract', 'ds', provider),
    'Dataset cannot take an input.'
  );
  for (const target of ['display', 'convert', 'rest']) {
    assert.equal(
      connectionRefusal(nodes, 'ds', target, provider),
      'Dataset connects only to OCR or LLM nodes.'
    );
  }
});

test('a node changing to OCR keeps only its Document source wire and that wire ports', () => {
  const ports = { source: 'right', target: 'left' } as const;
  for (const operation of ['file', 'dataset'] as const) {
    const input: GraphNode = { ...convert, id: 'input', operation };
    const node = {
      ...source,
      inputNodeIds: ['other', 'input'],
      ports: { other: ports, input: ports }
    };
    const kept = keepSourceInput([source, input], node);
    assert.deepEqual(kept.inputNodeIds, ['input']);
    assert.deepEqual(kept.ports, { input: ports });
  }
  const unsourced = keepSourceInput([source], {
    ...source,
    inputNodeIds: ['other'],
    ports: { other: ports }
  });
  assert.deepEqual(unsourced, { ...source, inputNodeIds: [] });
});

test('File, Display and TOON conversion use the same badge in each editor', () => {
  assert.equal(operationLabel({ operation: 'file' }), 'File');
  assert.equal(operationLabel({ operation: 'display', displayId: 3 }), 'Display #3');
  assert.equal(operationLabel({ operation: 'toon-json' }), 'TOON → JSON');
  assert.equal(operationLabel(source), undefined);
});
