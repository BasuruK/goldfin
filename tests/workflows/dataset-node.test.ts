import assert from 'node:assert/strict';
import { afterEach, describe, it, mock } from 'node:test';

import { ApiError } from '../../src/lib/request-core.ts';
import { operationLabel, type GraphNode } from '../../src/lib/graph-model.ts';
import {
  draftFingerprint,
  draftFromSaved,
  listWorkflows,
  updateWorkflow
} from '../../src/lib/workflows/api.ts';

// As internal/workflow.Node marshals them: `connectorId` and `inputNodeIds` are always present.
const dataset = {
  operation: 'dataset',
  id: 'd',
  name: 'Dataset',
  connectorId: '',
  inputNodeIds: []
};
const ocr = { id: 'o', name: 'OCR', connectorId: 'c1', inputNodeIds: ['d'] };

function graph(nodes: unknown[]) {
  return { id: 'g1', name: 'Invoices', nodes, createdAt: 'x', updatedAt: 'y' };
}

/** Lists the given graph, saves what was loaded, and returns both the draft and the request body. */
async function loadAndSave(nodes: unknown[]) {
  let sent = '';
  mock.method(globalThis, 'fetch', async (_url: string, init?: RequestInit) => {
    if (typeof init?.body === 'string') sent = init.body;
    return new Response(JSON.stringify(sent ? graph(nodes) : { workflows: [graph(nodes)] }));
  });
  const [loaded] = await listWorkflows();
  assert.ok(loaded);
  const draft = draftFromSaved(loaded);
  await updateWorkflow(loaded.id, loaded.name, draft);
  return { draft, body: JSON.parse(sent) as unknown };
}

afterEach(() => {
  mock.restoreAll();
});

describe('Dataset node', () => {
  it('sends the same request as before for a graph without a Dataset node', async () => {
    const file = { ...dataset, operation: 'file', name: 'File' };
    const { body } = await loadAndSave([file, ocr]);
    assert.deepEqual(body, { name: 'Invoices', nodes: [file, ocr] });
  });

  it('loads and saves a graph that starts from a Dataset node with no settings', async () => {
    const { body } = await loadAndSave([dataset, ocr]);
    assert.deepEqual(body, { name: 'Invoices', nodes: [dataset, ocr] });
  });

  it('saves a picked Dataset ID and a switched-off rate limit retry unchanged', async () => {
    const picked = { ...dataset, datasetId: 'ds1', failOnRateLimit: true };
    const { draft, body } = await loadAndSave([picked, ocr]);
    assert.equal(draft[0]?.datasetId, 'ds1');
    assert.equal(draft[0].failOnRateLimit, true);
    assert.deepEqual(body, { name: 'Invoices', nodes: [picked, ocr] });
  });

  it('omits an empty Dataset ID and a switched-on rate limit retry, as the server does', async () => {
    mock.method(globalThis, 'fetch', async (_url: string, init: RequestInit) => {
      assert.ok(typeof init.body === 'string');
      assert.deepEqual(JSON.parse(init.body), { name: 'Invoices', nodes: [dataset] });
      return new Response(JSON.stringify(graph([dataset])));
    });
    await updateWorkflow('g1', 'Invoices', [
      {
        ...dataset,
        operation: 'dataset',
        modelId: '',
        promptId: '',
        datasetId: '  ',
        failOnRateLimit: false
      }
    ]);
  });

  it('rejects a Dataset ID or rate limit setting of the wrong type', async () => {
    for (const invalid of [
      { datasetId: 1 },
      { datasetId: null },
      { failOnRateLimit: 'true' },
      { failOnRateLimit: null }
    ]) {
      mock.restoreAll();
      mock.method(globalThis, 'fetch', async () => {
        return new Response(JSON.stringify({ workflows: [graph([{ ...dataset, ...invalid }])] }));
      });
      await assert.rejects(listWorkflows(), ApiError, JSON.stringify(invalid));
    }
  });

  it('marks the draft as changed when either setting changes, and not once it is set back', () => {
    const fingerprint = (settings: Partial<GraphNode>) =>
      draftFingerprint({
        workflowId: 'g1',
        name: 'Invoices',
        nodes: [
          {
            ...dataset,
            operation: 'dataset',
            modelId: '',
            promptId: '',
            ...settings
          }
        ]
      });
    const untouched = fingerprint({});
    assert.notEqual(fingerprint({ datasetId: 'ds1' }), untouched);
    assert.notEqual(fingerprint({ failOnRateLimit: true }), untouched);
    assert.notEqual(fingerprint({ datasetId: 'ds1' }), fingerprint({ datasetId: 'ds2' }));
    assert.equal(fingerprint({ datasetId: '  ', failOnRateLimit: false }), untouched);
    assert.equal(fingerprint({ datasetId: ' ds1 ' }), fingerprint({ datasetId: 'ds1' }));
    assert.notEqual(
      fingerprint({ position: { x: 1, y: 2 } }),
      fingerprint({ position: { x: 3, y: 2 } })
    );
  });

  it('labels a Dataset node on the canvas', () => {
    assert.equal(operationLabel({ operation: 'dataset' }), 'Dataset');
  });
});
