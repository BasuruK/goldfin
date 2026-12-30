import assert from 'node:assert/strict';
import { afterEach, describe, it, mock } from 'node:test';
import * as api from '../../src/lib/datasets/api.ts';
import { ApiError } from '../../src/lib/request-core.ts';

const DATASET = { id: 'd1', name: 'Invoices', createdAt: '2026-01-01T00:00:00Z' };
const SUMMARY = { ...DATASET, documentCount: 2 };
const uploadedAt = '2026-01-02T00:00:00Z';
const DOCUMENT = { id: 'f1', name: 'a.pdf', mediaType: 'application/pdf', size: 5, uploadedAt };
const DETAIL = { ...DATASET, documents: [DOCUMENT] };
const FILE = new File(['%PDF-'], 'a.pdf');

/** Replies with `body`; the returned function reads back what fetch received and its timeout. */
function replyWith(status: number, body: unknown) {
  const timeout = mock.method(AbortSignal, 'timeout');
  const fetchMock = mock.method(globalThis, 'fetch', async () =>
    status === 204 ? new Response(null, { status }) : Response.json(body, { status })
  );
  return () => {
    const call = fetchMock.mock.calls[0];
    assert.ok(call, 'fetch was not called');
    const [path, init] = call.arguments as unknown as [string, RequestInit];
    const sends = `${init.method ?? 'GET'} ${path}`;
    const timeoutMs = timeout.mock.calls[0]?.arguments[0];
    return { sends, headers: init.headers, body: init.body, timeoutMs };
  };
}

async function assertApiError(promise: Promise<unknown>, kind: string, message: string) {
  await assert.rejects(promise, (error: unknown) => {
    assert.ok(error instanceof ApiError);
    assert.deepEqual([error.kind, error.message], [kind, message]);
    return true;
  });
}

afterEach(() => mock.restoreAll());

const DATASET_REJECTED = 'The Dataset request was rejected.';
/** Every route but upload. The id `a/b` shows that ids are encoded. */
const ROUTES = [
  {
    run: () => api.listDatasets(),
    sends: 'GET /api/v1/datasets',
    reply: { datasets: [SUMMARY] },
    returns: [SUMMARY]
  },
  {
    run: () => api.createDataset('Invoices'),
    sends: 'POST /api/v1/datasets',
    body: '{"name":"Invoices"}',
    status: 201,
    reply: SUMMARY,
    returns: SUMMARY
  },
  {
    run: () => api.getDataset('a/b'),
    sends: 'GET /api/v1/datasets/a%2Fb',
    reply: DETAIL,
    returns: DETAIL
  },
  {
    run: () => api.renameDataset('a/b', 'Invoices'),
    sends: 'PATCH /api/v1/datasets/a%2Fb',
    body: '{"name":"Invoices"}',
    reply: SUMMARY,
    returns: SUMMARY
  },
  {
    run: () => api.deleteDataset('a/b'),
    sends: 'DELETE /api/v1/datasets/a%2Fb',
    status: 204,
    // Longer than the server's delete budget: 200 Documents at 600 ms each.
    timeoutMs: 150_000
  },
  {
    run: () => api.deleteDocument('a/b', 'c/d'),
    sends: 'DELETE /api/v1/datasets/a%2Fb/documents/c%2Fd',
    status: 204,
    rejected: 'The Document request was rejected.'
  }
];

describe('Dataset and Document routes', () => {
  for (const route of ROUTES) {
    it(`sends ${route.sends} and returns the parsed reply`, async () => {
      const request = replyWith(route.status ?? 200, route.reply);
      assert.deepEqual(await route.run(), route.returns);
      assert.deepEqual(request(), {
        sends: route.sends,
        headers: route.body ? { 'Content-Type': 'application/json; charset=utf-8' } : undefined,
        body: route.body,
        timeoutMs: route.timeoutMs ?? 10_000
      });
    });
  }

  it('uploads one multipart part named document and outlasts the upload budget', async () => {
    const request = replyWith(201, DOCUMENT);
    assert.deepEqual(await api.uploadDocument('a/b', FILE), DOCUMENT);
    const { body, ...sent } = request();
    const sends = 'POST /api/v1/datasets/a%2Fb/documents';
    assert.deepEqual(sent, { sends, headers: undefined, timeoutMs: 330_000 });
    assert.ok(body instanceof FormData);
    assert.deepEqual([...body.keys()], ['document']);
    const part = body.get('document') as File;
    assert.deepEqual([part.name, await part.text()], ['a.pdf', '%PDF-']);
  });
});

const BAD_SUMMARIES = [
  null,
  { ...SUMMARY, id: 1 },
  { ...SUMMARY, name: 2 },
  { ...SUMMARY, createdAt: 3 },
  { ...SUMMARY, documentCount: '2' },
  { ...SUMMARY, documentCount: -1 },
  { ...SUMMARY, documentCount: 1.5 }
];
const BAD_DOCUMENTS = [
  null,
  { ...DOCUMENT, id: 1 },
  { ...DOCUMENT, name: 2 },
  { ...DOCUMENT, mediaType: 3 },
  { ...DOCUMENT, size: '5' },
  { ...DOCUMENT, size: 0 },
  { ...DOCUMENT, size: -5 },
  { ...DOCUMENT, size: 1.5 },
  { ...DOCUMENT, uploadedAt: 4 }
];
const BAD_LISTS = [
  { datasets: null },
  ...BAD_SUMMARIES.map((bad) => ({ datasets: [SUMMARY, bad] }))
];
const BAD_DETAILS = [
  null,
  DATASET,
  { ...DETAIL, id: 1 },
  ...BAD_DOCUMENTS.map((bad) => ({ ...DATASET, documents: [DOCUMENT, bad] }))
];
const MALFORMED_REPLIES: [string, () => Promise<unknown>, unknown[]][] = [
  ['listDatasets', () => api.listDatasets(), BAD_LISTS],
  ['createDataset', () => api.createDataset('A'), BAD_SUMMARIES],
  ['renameDataset', () => api.renameDataset('d1', 'A'), BAD_SUMMARIES],
  ['getDataset', () => api.getDataset('d1'), BAD_DETAILS],
  ['uploadDocument', () => api.uploadDocument('d1', FILE), BAD_DOCUMENTS]
];

describe('malformed replies', () => {
  for (const [name, run, bodies] of MALFORMED_REPLIES) {
    it(`${name} refuses an unexpected reply`, async () => {
      for (const body of bodies) {
        replyWith(200, body);
        await assertApiError(run(), 'malformed', 'Goldfin returned an unexpected response.');
        mock.restoreAll();
      }
    });
  }
});

it('accepts a new Dataset, which holds no Documents', async () => {
  replyWith(201, { ...SUMMARY, documentCount: 0 });
  assert.equal((await api.createDataset('Invoices')).documentCount, 0);
});

describe('delete replies', () => {
  it('counts a Dataset or Document as deleted only on 204', async () => {
    for (const run of [() => api.deleteDataset('d1'), () => api.deleteDocument('d1', 'f1')]) {
      replyWith(200, '<!doctype html>');
      await assertApiError(run(), 'malformed', 'Goldfin returned an unexpected response.');
      mock.restoreAll();
    }
  });
});

const CALLS = [
  ...ROUTES,
  { run: () => api.uploadDocument('d1', FILE), rejected: 'The Document was rejected.' }
];

describe('request failures', () => {
  it('surfaces the server reason for a refusal, or names what was rejected', async () => {
    const refusals: [number, string][] = [
      [400, 'The Document is empty.'],
      [404, 'Dataset not found.'],
      [409, 'The Dataset already holds 200 Documents.'],
      [413, 'The Document is over 30 MB.']
    ];
    for (const { run, rejected = DATASET_REJECTED } of CALLS) {
      for (const [status, message] of refusals) {
        replyWith(status, { message });
        await assertApiError(run(), 'rejected', message);
        mock.restoreAll();
      }
      replyWith(400, {});
      await assertApiError(run(), 'rejected', rejected);
      mock.restoreAll();
    }
  });

  it('tells an unreachable API and a timeout apart from a refusal', async () => {
    const unreachable = 'Could not reach the API. Check that Goldfin is running, then try again.';
    const failures = [
      ['TypeError', 'unreachable', unreachable],
      ['TimeoutError', 'timeout', 'The request timed out. Try again.']
    ] as const;
    for (const { run } of CALLS) {
      for (const [name, kind, message] of failures) {
        mock.method(globalThis, 'fetch', async () => {
          throw Object.assign(new Error('transport'), { name });
        });
        await assertApiError(run(), kind, message);
        mock.restoreAll();
      }
    }
  });
});

describe('Test Data paths', () => {
  it('links to one Dataset by its encoded id', () => {
    assert.equal(api.datasetHref('a&b'), '/evaluations/test-data/?dataset=a%26b');
  });
});
