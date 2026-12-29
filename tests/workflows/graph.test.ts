import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { missingDatasetError } from '../../src/lib/graph-connection.ts';
import { sinkNodeIds, validateWorkflowGraph } from '../../src/lib/workflows/graph.ts';
import type { WorkflowNodeDraft } from '../../src/lib/workflows/api.ts';

const ocr: WorkflowNodeDraft = {
  id: 'ocr',
  name: 'OCR',
  connectorId: 'c-ocr',
  modelId: '',
  promptId: '',
  inputNodeIds: []
};

const llm: WorkflowNodeDraft = {
  id: 'llm',
  name: 'Extract',
  connectorId: 'c-llm',
  modelId: 'gpt-4o',
  promptId: 'p1',
  inputNodeIds: ['ocr']
};

describe('validateWorkflowGraph', () => {
  const provider = (id: string) =>
    id === 'c-ocr'
      ? { providerType: 'azure_document_intelligence' }
      : id === 'c-llm'
        ? { providerType: 'azure_foundry', kind: 'llm' as const }
        : undefined;

  it('rejects duplicate node names', () => {
    const second = { ...llm, id: 'llm2', name: 'Extract' };
    const result = validateWorkflowGraph('W', [ocr, llm, second], provider);
    assert.ok(result.kind === 'invalid' && /unique/i.test(result.message));
  });

  it('accepts a valid OCR → LLM graph', () => {
    const result = validateWorkflowGraph('W', [ocr, llm], provider);
    assert.equal(result.kind, 'valid');
  });

  it('rejects a cycle', () => {
    const a: WorkflowNodeDraft = { ...llm, id: 'a', name: 'A', inputNodeIds: ['b'] };
    const b: WorkflowNodeDraft = { ...llm, id: 'b', name: 'B', inputNodeIds: ['a'] };
    const result = validateWorkflowGraph('W', [ocr, a, b], provider);
    assert.ok(result.kind === 'invalid' && /cycle/i.test(result.message));
  });

  it('accepts a graph with no nodes, because the server saves one', () => {
    const result = validateWorkflowGraph('W', [], provider);
    assert.equal(result.kind, 'valid');
  });

  it('counts workflow name length in Unicode code points', () => {
    const long = '日'.repeat(81);
    const result = validateWorkflowGraph(long, [ocr, llm], provider);
    assert.ok(result.kind === 'invalid' && /80 characters/i.test(result.message));
  });
});

describe('sinkNodeIds', () => {
  it('marks leaf nodes without downstream consumers', () => {
    const sinks = sinkNodeIds([ocr, llm]);
    assert.ok(sinks.llm);
    assert.ok(!sinks.ocr);
  });
});

describe('Workflow validation messages', () => {
  const byConnector = (id: string) => {
    switch (id) {
      case 'c-ocr':
        return { providerType: 'azure_document_intelligence' };
      case 'c-foundry':
        return { providerType: 'azure_foundry' };
      case 'c-llm':
        return { providerType: 'openai' };
      case 'c-rest':
        return { providerType: 'web_request' };
      case 'c-unsupported':
        return { providerType: 'unsupported' };
      default:
        return undefined;
    }
  };
  const convert: WorkflowNodeDraft = {
    ...ocr,
    id: 'convert',
    name: 'Convert',
    connectorId: '',
    operation: 'toon-json',
    inputNodeIds: ['llm']
  };
  const display: WorkflowNodeDraft = {
    ...ocr,
    id: 'display',
    name: 'Result',
    connectorId: '',
    operation: 'display',
    inputNodeIds: ['convert']
  };

  it('accepts TOON conversion into a Display and trims Connector-backed inputs', () => {
    assert.deepEqual(
      validateWorkflowGraph(
        'Invoices',
        [ocr, { ...llm, inputNodeIds: [' ', ' ocr '], format: 'toon' }, convert, display],
        byConnector
      ),
      { kind: 'valid' }
    );
    assert.deepEqual(
      validateWorkflowGraph(
        'Invoices',
        [
          { ...ocr, connectorId: 'c-foundry', modelId: 'read' },
          { ...ocr, connectorId: 'c-rest', id: 'rest', name: 'REST' }
        ],
        byConnector
      ),
      { kind: 'valid' }
    );
    assert.deepEqual(validateWorkflowGraph('日'.repeat(80), [ocr], byConnector), { kind: 'valid' });
  });

  it('wires one File to OCR and directly to an LLM alongside OCR text', () => {
    const file: WorkflowNodeDraft = {
      ...ocr,
      id: 'f',
      name: 'File',
      connectorId: '',
      operation: 'file'
    };
    const wired = { ...ocr, inputNodeIds: ['f'] };
    const validate = (...nodes: WorkflowNodeDraft[]) =>
      validateWorkflowGraph('W', [file, ...nodes], byConnector);
    assert.deepEqual(validate(), { kind: 'valid' });
    for (const field of [
      { connectorId: 'c-ocr' },
      { modelId: 'model' },
      { promptId: 'prompt' },
      { format: 'text' } as const
    ]) {
      assert.deepEqual(validateWorkflowGraph('W', [{ ...file, ...field }], byConnector), {
        kind: 'invalid',
        message: 'Invalid Workflow.'
      });
    }
    assert.deepEqual(validate(wired, { ...llm, inputNodeIds: ['f', 'ocr'] }), { kind: 'valid' });
    assert.deepEqual(validate({ ...llm, inputNodeIds: ['f'] }), { kind: 'valid' });
    assert.deepEqual(
      validate({ ...ocr, inputNodeIds: ['  f ', ' '] }, llm, { ...display, inputNodeIds: ['llm'] }),
      { kind: 'valid' }
    );
    const invalid: [WorkflowNodeDraft, string][] = [
      [{ ...file, name: 'Copy', id: 'copy' }, 'Use only one File node.'],
      [ocr, 'Connect File to OCR.'],
      [{ ...ocr, inputNodeIds: ['other'] }, 'Connect File to OCR.'],
      [{ ...ocr, inputNodeIds: ['f', 'other'] }, 'Connect File to OCR.'],
      [{ ...wired, connectorId: 'c-rest' }, 'File connects only to OCR or LLM nodes.'],
      [{ ...display, inputNodeIds: ['f'] }, 'File connects only to OCR or LLM nodes.'],
      [{ ...convert, inputNodeIds: ['f'] }, 'File connects only to OCR or LLM nodes.']
    ];
    for (const [node, message] of invalid) {
      assert.deepEqual(validate(node), { kind: 'invalid', message });
    }
    assert.deepEqual(
      validateWorkflowGraph('W', [{ ...file, inputNodeIds: ['ocr'] }, wired], byConnector),
      {
        kind: 'invalid',
        message: 'File cannot take an input.'
      }
    );
  });

  const source = (operation: 'file' | 'dataset', id: string, name: string): WorkflowNodeDraft => ({
    ...ocr,
    id,
    name,
    connectorId: '',
    operation
  });
  const dataset = source('dataset', 'ds', 'Invoices');

  it('wires a Dataset to OCR and LLM nodes exactly as it wires a File', () => {
    const wired = { ...ocr, inputNodeIds: ['ds'] };
    const validate = (...nodes: WorkflowNodeDraft[]) =>
      validateWorkflowGraph('W', [dataset, ...nodes], byConnector);
    assert.deepEqual(validate(wired, { ...llm, inputNodeIds: ['ds', 'ocr'] }), { kind: 'valid' });
    const invalid: [WorkflowNodeDraft, string][] = [
      [ocr, 'Connect Dataset to OCR.'],
      [{ ...wired, connectorId: 'c-rest' }, 'Dataset connects only to OCR or LLM nodes.'],
      // The API refuses a REST node beside a Document source even when nothing feeds it.
      [{ ...ocr, connectorId: 'c-rest' }, 'Dataset connects only to OCR or LLM nodes.'],
      [{ ...display, inputNodeIds: ['ds'] }, 'Dataset connects only to OCR or LLM nodes.']
    ];
    for (const [node, message] of invalid) {
      assert.deepEqual(validate(node), { kind: 'invalid', message });
    }
  });

  it('refuses a Dataset with an input, Connector, model, Prompt or format', () => {
    for (const [field, message] of [
      [{ inputNodeIds: ['ocr'] }, 'Dataset cannot take an input.'],
      [{ connectorId: 'c-ocr' }, 'Invalid Workflow.'],
      [{ modelId: 'model' }, 'Invalid Workflow.'],
      [{ promptId: 'prompt' }, 'Invalid Workflow.'],
      [{ format: 'text' } as const, 'Invalid Workflow.']
    ] as const) {
      assert.deepEqual(
        validateWorkflowGraph(
          'W',
          [
            { ...dataset, ...field, inputNodeIds: 'inputNodeIds' in field ? ['ocr'] : [] },
            { ...ocr, inputNodeIds: ['ds'] }
          ],
          byConnector
        ),
        { kind: 'invalid', message }
      );
    }
  });

  it('refuses a second Document source', () => {
    const file = source('file', 'f', 'File');
    const other = source('dataset', 'ds2', 'Receipts');
    const cases: [WorkflowNodeDraft[], string][] = [
      [[file, dataset], 'Use a File node or a Dataset node, not both.'],
      [[dataset, file], 'Use a File node or a Dataset node, not both.'],
      [[dataset, other], 'Use only one Dataset node.']
    ];
    for (const [nodes, message] of cases) {
      assert.deepEqual(validateWorkflowGraph('W', nodes, byConnector), {
        kind: 'invalid',
        message
      });
    }
  });

  it('refuses Dataset settings on any node but a Dataset', () => {
    for (const node of [ocr, source('file', 'f', 'File')]) {
      for (const setting of [{ datasetId: 'ds1' }, { failOnRateLimit: true }]) {
        assert.deepEqual(validateWorkflowGraph('W', [{ ...node, ...setting }], byConnector), {
          kind: 'invalid',
          message: 'Invalid Workflow.'
        });
      }
      const unset = { ...node, datasetId: '  ', failOnRateLimit: false };
      assert.deepEqual(validateWorkflowGraph('W', [unset], byConnector), { kind: 'valid' });
    }
    const picked = { ...dataset, datasetId: 'ds1', failOnRateLimit: true };
    assert.deepEqual(validateWorkflowGraph('W', [picked], byConnector), { kind: 'valid' });
  });

  it('asks for a Dataset without stopping the save, because the server accepts none', () => {
    for (const datasetId of [undefined, '', '  ']) {
      const unpicked = { ...dataset, datasetId };
      assert.equal(missingDatasetError(unpicked), 'Choose a Dataset');
      assert.deepEqual(validateWorkflowGraph('W', [unpicked], byConnector), { kind: 'valid' });
    }
    assert.equal(missingDatasetError({ ...dataset, datasetId: 'ds1' }), null);
    assert.equal(missingDatasetError(source('file', 'f', 'File')), null);
  });

  it('identifies the concrete reason a node cannot run', () => {
    const cases: [WorkflowNodeDraft[], string][] = [
      [[{ ...ocr, name: ' ' }], 'Every node needs a name.'],
      [[ocr, { ...llm, name: ' OCR ' }], 'Node names must be unique within a Workflow.'],
      [[{ ...ocr, connectorId: ' ' }], 'Every node needs a Connector.'],
      [[{ ...ocr, connectorId: 'missing' }], 'Every node needs a saved Connector.'],
      [[{ ...ocr, connectorId: 'c-unsupported' }], 'Invalid Workflow.'],
      [[{ ...ocr, promptId: 'p1' }], 'Invalid Workflow.'],
      [
        [ocr, { ...ocr, id: 'other', name: 'Other', inputNodeIds: ['ocr'] }],
        'OCR nodes cannot take upstream inputs.'
      ],
      [[{ ...ocr, connectorId: 'c-foundry' }], 'Choose a model for OCR.'],
      [[{ ...ocr, modelId: 'read' }], 'Invalid Workflow.'],
      [[ocr, { ...llm, promptId: ' ' }], 'Choose a Prompt for Extract.'],
      [[ocr, { ...llm, modelId: ' ' }], 'Choose a model for Extract.'],
      [[ocr, { ...llm, inputNodeIds: [' '] }], 'Extract needs at least one upstream input.'],
      [[ocr, { ...llm, inputNodeIds: ['missing'] }], 'Invalid Workflow.'],
      [[ocr, llm, convert], 'Convert requires TOON output.'],
      [[ocr, llm, { ...convert, inputNodeIds: ['llm', 'ocr'] }], 'Convert needs one input.'],
      [
        [
          ocr,
          llm,
          { ...display, inputNodeIds: ['ocr'] },
          { ...llm, id: 'second', name: 'Second', inputNodeIds: ['display'] }
        ],
        'Display has no output.'
      ]
    ];
    for (const [nodes, message] of cases) {
      assert.deepEqual(validateWorkflowGraph('Invoices', nodes, byConnector), {
        kind: 'invalid',
        message
      });
    }
    assert.deepEqual(validateWorkflowGraph(' ', [], byConnector), {
      kind: 'invalid',
      message: 'Enter a Workflow name before saving.'
    });
  });
});
