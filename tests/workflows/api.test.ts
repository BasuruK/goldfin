import assert from 'node:assert/strict';
import { afterEach, describe, it, mock } from 'node:test';
import { ApiError } from '../../src/lib/request-core.ts';
import {
  badgeForConnector,
  createWorkflow,
  createSavedWorkflow,
  listSavedWorkflows,
  getSavedWorkflow,
  patchSavedWorkflow,
  deleteSavedWorkflow,
  deleteWorkflow,
  draftFromSaved,
  getSavedProbe,
  listWorkflows,
  nodeKindForConnector,
  runWorkflowProbe,
  type WorkflowNodeDraft
} from '../../src/lib/workflows/api.ts';

const NODE: WorkflowNodeDraft = {
  id: 'n1',
  name: 'OCR',
  connectorId: 'c1',
  modelId: '',
  promptId: '',
  inputNodeIds: []
};

function jsonResponse(status: number, body: unknown) {
  return {
    ok: status >= 200 && status < 300,
    status,
    async json() {
      return body;
    }
  };
}

function replyWith(status: number, body: unknown) {
  mock.method(globalThis, 'fetch', async () => jsonResponse(status, body));
}

afterEach(() => mock.restoreAll());

describe('badgeForConnector', () => {
  it('maps connector provider types to badges', () => {
    assert.equal(badgeForConnector({ providerType: 'openai' }), 'LLM');
    assert.equal(badgeForConnector({ providerType: 'azure_document_intelligence' }), 'OCR');
    assert.equal(badgeForConnector({ providerType: 'web_request' }), 'REST');
    assert.equal(badgeForConnector(undefined), 'Unset');
  });
});

describe('nodeKindForConnector', () => {
  it('maps OCR and LLM provider kinds', () => {
    assert.equal(nodeKindForConnector({ providerType: 'azure_document_intelligence' }), 'document');
    assert.equal(nodeKindForConnector({ providerType: 'openai' }), 'llm');
    assert.equal(nodeKindForConnector({ providerType: 'unknown' }), null);
  });
});

describe('listWorkflows', () => {
  it('parses a list payload', async () => {
    replyWith(200, {
      workflows: [
        {
          id: 'w1',
          name: 'Invoices',
          createdAt: '2026-01-01T00:00:00Z',
          updatedAt: '2026-01-01T00:00:00Z',
          nodes: [{ id: 'n1', name: 'OCR', connectorId: 'c1', inputNodeIds: [] }]
        }
      ]
    });
    const items = await listWorkflows();
    assert.equal(items.length, 1);
    assert.equal(items[0]?.name, 'Invoices');
  });

  it('keeps a saved folder color and rejects one that is not a string', async () => {
    const workflow = { id: 'w1', name: 'Invoices', createdAt: 'x', updatedAt: 'x', nodes: [] };
    replyWith(200, { workflows: [{ ...workflow, color: '#7a3fc0' }] });
    assert.equal((await listWorkflows())[0]?.color, '#7a3fc0');
    replyWith(200, { workflows: [{ ...workflow, color: 42 }] });
    await assert.rejects(listWorkflows());
  });
});

describe('createWorkflow', () => {
  it('posts a trimmed graph', async () => {
    const fetchMock = mock.method(globalThis, 'fetch', async (_url: string, init?: RequestInit) => {
      const raw = init?.body;
      const body = JSON.parse(typeof raw === 'string' ? raw : '{}') as { name: string };
      assert.equal(body.name, 'Invoices');
      return jsonResponse(201, {
        id: 'w1',
        name: 'Invoices',
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z',
        nodes: [{ id: 'n1', name: 'OCR', connectorId: 'c1', inputNodeIds: [] }]
      });
    });
    const saved = await createWorkflow(' Invoices ', [NODE]);
    assert.equal(saved.id, 'w1');
    assert.equal(fetchMock.mock.calls.length, 1);
  });
});

describe('draftFromSaved', () => {
  const saved = {
    id: 'w1',
    name: 'Invoices',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    nodes: [
      { id: 'n1', name: 'OCR', connectorId: 'c1', inputNodeIds: [], position: { x: 40, y: 120 } },
      {
        id: 'n2',
        name: 'Extract',
        connectorId: 'c2',
        modelId: 'gpt-4o',
        promptId: 'p1',
        inputNodeIds: ['n1']
      }
    ]
  };

  it('converts saved nodes into drafts, keeping a stored position and adding no position key', () => {
    assert.deepEqual(draftFromSaved(saved), [
      {
        id: 'n1',
        name: 'OCR',
        connectorId: 'c1',
        modelId: '',
        promptId: '',
        inputNodeIds: [],
        position: { x: 40, y: 120 }
      },
      {
        id: 'n2',
        name: 'Extract',
        connectorId: 'c2',
        modelId: 'gpt-4o',
        promptId: 'p1',
        inputNodeIds: ['n1']
      }
    ]);
  });
});

describe('deleteWorkflow', () => {
  it('treats 204 as success', async () => {
    replyWith(204, null);
    await assert.doesNotReject(deleteWorkflow('w1'));
  });

  it('maps 404 to rejection', async () => {
    replyWith(404, { message: 'Workflow not found.' });
    await assert.rejects(deleteWorkflow('missing'), (error: unknown) => {
      assert.ok(error instanceof ApiError);
      return true;
    });
  });
});

describe('runWorkflowProbe', () => {
  it('parses usage on LLM nodes and rejects bad usage', async () => {
    mock.method(globalThis, 'fetch', async (url: string) => {
      if (String(url).includes('/probe')) {
        return jsonResponse(200, {
          workflowId: 'w1',
          saved: true,
          nodes: [
            {
              nodeId: 'n1',
              nodeName: 'LLM',
              kind: 'llm',
              status: 'completed',
              text: 'ok',
              durationMs: 1,
              usage: { inputTokens: 1, outputTokens: 2, totalTokens: 3 }
            }
          ]
        });
      }
      return jsonResponse(404, { message: 'Workflow not found.' });
    });
    const file = new File(['x'], 'fixture.pdf', { type: 'application/pdf' });
    const result = await runWorkflowProbe('w1', file, 1);
    assert.equal(result.nodes[0]?.usage?.totalTokens, 3);

    mock.restoreAll();
    mock.method(globalThis, 'fetch', async () =>
      jsonResponse(200, {
        workflowId: 'w1',
        saved: true,
        nodes: [
          {
            nodeId: 'n1',
            nodeName: 'LLM',
            kind: 'llm',
            status: 'completed',
            text: 'ok',
            durationMs: 1,
            usage: 'x'
          }
        ]
      })
    );
    await assert.rejects(runWorkflowProbe('w1', file, 1));
  });

  it('parses node probe results', async () => {
    mock.method(globalThis, 'fetch', async () =>
      jsonResponse(200, {
        workflowId: 'w1',
        saved: true,
        nodes: [
          {
            nodeId: 'n1',
            nodeName: 'OCR',
            kind: 'ocr',
            status: 'completed',
            text: 'text',
            durationMs: 12
          },
          {
            nodeId: 'n2',
            nodeName: 'Extract',
            kind: 'llm',
            status: 'incomplete',
            stopReason: 'max_tokens',
            text: 'partial',
            promptVersion: 2,
            durationMs: 34
          }
        ]
      })
    );
    const file = new File(['x'], 'fixture.pdf', { type: 'application/pdf' });
    const result = await runWorkflowProbe('w1', file, 2);
    assert.equal(result.nodes.length, 2);
    assert.equal(result.nodes[1]?.promptVersion, 2);
    assert.equal(result.nodes[1].stopReason, 'max_tokens');
  });
});
describe('Workflow operation payloads', () => {
  const workflow = {
    id: 'workflow 1',
    name: 'Invoices',
    createdAt: 'created',
    updatedAt: 'updated'
  };
  const source = {
    id: 'source',
    name: 'Extract',
    connectorId: 'c2',
    modelId: 'model',
    promptId: 'p1',
    format: 'toon',
    inputNodeIds: []
  };
  const operation = {
    id: 'convert',
    name: 'Convert',
    connectorId: '',
    operation: 'toon-json',
    inputNodeIds: ['source'],
    ports: { source: { source: 'bottom', target: 'top' } }
  };
  const display = {
    id: 'display',
    name: 'Result',
    connectorId: '',
    operation: 'display',
    inputNodeIds: ['convert'],
    displayId: 1,
    inactive: false,
    ports: { convert: { source: 'right', target: 'left' } },
    position: { x: 4, y: 0 }
  };

  it('round-trips operation settings and omits absent Connector fields', async () => {
    const file = { id: 'f', name: 'File', connectorId: '', operation: 'file', inputNodeIds: [] };
    const input = { ...source, inputNodeIds: ['f'] };
    const saved = { ...workflow, nodes: [input, operation, display, file] };
    mock.method(globalThis, 'fetch', async (url: string, init?: RequestInit) => {
      assert.match(String(url), /\/api\/v1\/workflows$/);
      assert.equal(init?.method, 'POST');
      assert.equal(
        new Headers(init.headers).get('content-type'),
        'application/json; charset=utf-8'
      );
      assert.ok(typeof init.body === 'string');
      assert.deepEqual(JSON.parse(init.body), { name: 'Invoices', nodes: saved.nodes });
      return jsonResponse(201, saved);
    });
    const nodes = await createWorkflow(' Invoices ', [
      {
        ...NODE,
        ...input,
        name: ' Extract ',
        modelId: ' model ',
        promptId: ' p1 ',
        format: 'toon'
      },
      {
        ...NODE,
        ...operation,
        operation: 'toon-json',
        ports: { source: { source: 'bottom', target: 'top' } }
      },
      {
        ...NODE,
        ...display,
        operation: 'display',
        ports: { convert: { source: 'right', target: 'left' } }
      },
      { ...NODE, ...file, operation: 'file' }
    ]);
    assert.deepEqual(nodes, saved);
    assert.equal(draftFromSaved(nodes)[2]?.inactive, false);
    assert.equal(draftFromSaved(nodes)[1]?.ports?.source?.target, 'top');
  });

  it('accepts legacy nodes and all supported formats and port sides', async () => {
    const nodes = ['text', 'toon', 'json'].map((format) => ({
      ...source,
      format,
      inputNodeIds: undefined,
      position: null,
      modelId: '',
      promptId: undefined
    }));
    replyWith(200, { workflows: [{ ...workflow, nodes }] });
    assert.deepEqual(
      (await listWorkflows())[0]?.nodes,
      nodes.map(({ format }) => ({
        id: 'source',
        name: 'Extract',
        connectorId: 'c2',
        format,
        inputNodeIds: []
      }))
    );
  });

  it('rejects malformed Workflow records and nodes at the API boundary', async () => {
    const fields = [
      { operation: 'merge' },
      { format: 'csv' },
      { displayId: '1' },
      { displayId: 0 },
      { displayId: 1.5 },
      { displayId: Number.MAX_SAFE_INTEGER + 1 },
      { inactive: 'true' },
      { ports: [] },
      { ports: { source: null } },
      { ports: { source: { source: 'middle', target: 'top' } } },
      { ports: { source: { source: 'bottom', target: 'middle' } } },
      { id: 1 },
      { name: 1 },
      { connectorId: 1 },
      { inputNodeIds: [1] },
      { inputNodeIds: 'source' },
      { position: [] },
      { position: { x: '0', y: 0 } },
      { position: { x: 0 } },
      { position: { x: Number.NaN, y: 0 } },
      { position: { x: 0, y: Infinity } }
    ];
    for (const invalid of [
      null,
      { ...workflow, id: 1 },
      { ...workflow, name: 1 },
      { ...workflow, createdAt: 1 },
      { ...workflow, updatedAt: 1 },
      { ...workflow, nodes: null },
      { ...workflow, nodes: [null] },
      ...fields.map((field) => ({ ...workflow, nodes: [{ ...source, ...field }] }))
    ]) {
      mock.restoreAll();
      replyWith(200, { workflows: [invalid] });
      await assert.rejects(listWorkflows(), ApiError, JSON.stringify(invalid));
    }
  });
});

describe('Workflow Probe protocol', () => {
  const file = new File(['document'], 'fixture.pdf', { type: 'application/pdf' });
  const node = {
    nodeId: 'n1',
    nodeName: 'Extract',
    kind: 'llm',
    status: 'failed',
    durationMs: 0,
    error: 'Endpoint rejected',
    modelId: 'gpt-test'
  };

  it('sends only the Document, preserves failed results, and encodes the Workflow ID', async () => {
    mock.method(globalThis, 'fetch', async (url: string, init?: RequestInit) => {
      assert.match(String(url), /\/api\/v1\/saved-workflows\/workflow%201\/probe$/);
      assert.equal(init?.method, 'POST');
      assert.equal(new Headers(init.headers).get('Goldfin-Node-Outputs'), 'true');
      assert.ok(init.body instanceof FormData);
      assert.deepEqual([...init.body.keys()], ['document']);
      const document = init.body.get('document');
      assert.ok(document instanceof File);
      assert.equal(document.name, 'fixture.pdf');
      assert.equal(await document.text(), 'document');
      return jsonResponse(200, { workflowId: 'workflow 1', saved: true, nodes: [node] });
    });
    assert.deepEqual(await runWorkflowProbe('workflow 1', file, 0), {
      workflowId: 'workflow 1',
      saved: true,
      nodes: [node]
    });
  });

  it('sends only the id of a stored Document', async () => {
    mock.method(globalThis, 'fetch', async (_url: string, init?: RequestInit) => {
      assert.ok(init?.body instanceof FormData);
      assert.deepEqual([...init.body], [['documentId', 'doc-1']]);
      return jsonResponse(200, { workflowId: 'w', saved: true, nodes: [] });
    });
    await runWorkflowProbe('w', { id: 'doc-1' }, 1);
  });

  it('carries whether the Probe was saved', async () => {
    replyWith(200, { workflowId: 'w', saved: false, nodes: [] });
    assert.equal((await runWorkflowProbe('w', file, 1)).saved, false);
  });

  it('rejects malformed Probe responses and preserves status-specific errors', async () => {
    for (const result of [
      null,
      { workflowId: 1, saved: true, nodes: [] },
      { workflowId: 'w', nodes: [] },
      { workflowId: 'w', saved: 'true', nodes: [] },
      { workflowId: 'w', saved: true, nodes: {} },
      ...[
        null,
        { ...node, nodeId: 1 },
        { ...node, nodeName: 1 },
        { ...node, kind: 1 },
        { ...node, status: 'pending' },
        { ...node, durationMs: '0' },
        { ...node, durationMs: Infinity }
      ].map((item) => ({ workflowId: 'w', saved: true, nodes: [item] }))
    ]) {
      mock.restoreAll();
      replyWith(200, result);
      await assert.rejects(runWorkflowProbe('w', file, 1), ApiError);
    }
    for (const [status, message] of [
      [408, 'The Workflow Probe timed out.'],
      [504, 'The Workflow Probe timed out.'],
      [500, 'Goldfin is unavailable right now. Try again.'],
      [413, 'Request is too large.'],
      [415, 'Choose a PDF, JPEG or PNG. Use DOCX only with OCR, and UTF-8 text only with LLMs.'],
      [422, 'Invalid Workflow Probe request.']
    ] as const) {
      mock.restoreAll();
      replyWith(status, {});
      await assert.rejects(runWorkflowProbe('w', file, 1), { message });
    }
  });
});

describe('saved Workflow library', () => {
  const entry = {
    id: 'daily 1',
    name: 'Daily',
    graphId: 'g1',
    graphName: 'Invoices',
    nodes: [],
    createdAt: 'x',
    updatedAt: 'y'
  };

  it('writes only the name and graph link and keeps Workflow edits separate', async () => {
    const path = '/api/v1/saved-workflows';
    const item = path + '/daily%201';
    const calls: unknown[] = [];
    mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
      calls.push([
        String(url),
        init.method ?? 'GET',
        typeof init.body === 'string' ? JSON.parse(init.body) : null,
        new Headers(init.headers).get('content-type')
      ]);
      return jsonResponse(
        init.method === 'DELETE' ? 204 : 200,
        url === path && !init.method ? { workflows: [entry] } : entry
      );
    });
    assert.deepEqual(await listSavedWorkflows(), [entry]);
    assert.deepEqual(await getSavedWorkflow(entry.id), entry);
    assert.deepEqual(await createSavedWorkflow(' Daily ', 'g1'), entry);
    assert.deepEqual(await patchSavedWorkflow(entry.id, { color: '#123456' }), entry);
    await deleteSavedWorkflow(entry.id);
    assert.deepEqual(calls, [
      [path, 'GET', null, null],
      [item, 'GET', null, null],
      [path, 'POST', { name: 'Daily', graphId: 'g1' }, 'application/json'],
      [item, 'PATCH', { color: '#123456' }, 'application/json'],
      [item, 'DELETE', null, null]
    ]);
  });

  it('rejects missing links and malformed responses', async () => {
    for (const invalid of [
      null,
      { ...entry, graphId: 1 },
      { ...entry, graphId: '' },
      { ...entry, graphName: 1 },
      { ...entry, nodes: null }
    ]) {
      replyWith(200, { workflows: [invalid] });
      await assert.rejects(listSavedWorkflows(), ApiError);
      mock.restoreAll();
    }
    replyWith(200, { workflows: {} });
    await assert.rejects(listSavedWorkflows(), ApiError);
  });
});

describe('saved Probe', () => {
  const probe = {
    workflowId: 'w 1',
    workflowName: 'Daily',
    graphNodes: [{ id: 'n1', name: 'OCR', connectorId: 'c1', inputNodeIds: [] }],
    nodes: [{ nodeId: 'n1', nodeName: 'OCR', kind: 'ocr', status: 'completed', durationMs: 1 }],
    documentName: 'invoice.pdf',
    documentSize: 12345,
    durationMs: 4200,
    finishedAt: '2026-12-22T15:00:00Z'
  };

  it('reads the whole saved Probe, or null when there is none', async () => {
    mock.method(globalThis, 'fetch', async (url: string) => {
      assert.match(String(url), /\/api\/v1\/saved-workflows\/w%201\/probe$/);
      return jsonResponse(200, { probe });
    });
    assert.deepEqual(await getSavedProbe('w 1'), {
      ...probe,
      finishedAt: Date.parse(probe.finishedAt)
    });
    mock.restoreAll();
    replyWith(200, { probe: null });
    assert.equal(await getSavedProbe('w 1'), null);
  });

  it('rejects a malformed saved Probe', async () => {
    for (const body of [
      null,
      {},
      { workflowId: 'w 1', nodes: [] },
      ...[
        { workflowId: 1 },
        { workflowName: 1 },
        { graphNodes: {} },
        { graphNodes: [null] },
        { nodes: {} },
        { nodes: [null] },
        { documentName: 1 },
        { documentSize: '1' },
        { documentSize: Infinity },
        { durationMs: '1' },
        { durationMs: Infinity },
        { finishedAt: 'never' },
        { finishedAt: 1 }
      ].map((change) => ({ probe: { ...probe, ...change } }))
    ]) {
      mock.restoreAll();
      replyWith(200, body);
      await assert.rejects(getSavedProbe('w'), ApiError, JSON.stringify(body));
    }
  });
});
