import assert from 'node:assert/strict';
import { afterEach, describe, it, mock } from 'node:test';
import { checkToonSamples, formatUpdatedAt, graphNameError } from '../../src/lib/graphs/api.ts';

describe('graphNameError', () => {
  it('names the library in validation errors', () => {
    assert.equal(graphNameError(' '), 'Enter a name for the Node Graph.');
    assert.equal(graphNameError(' ', 'Workflow'), 'Enter a name for the Workflow.');
    assert.equal(
      graphNameError('日'.repeat(81), 'Workflow'),
      'Workflow name must be 80 characters or fewer.'
    );
  });

  it('accepts a name', () => {
    assert.equal(graphNameError('Invoices'), null);
  });

  it('accepts a padded name', () => {
    assert.equal(graphNameError('  Invoices  '), null);
  });

  it('rejects an empty name', () => {
    assert.match(graphNameError('') ?? '', /name/i);
  });

  it('rejects a whitespace-only name', () => {
    assert.match(graphNameError('   ') ?? '', /name/i);
  });

  it('counts name length in Unicode code points', () => {
    assert.equal(graphNameError('日'.repeat(80)), null);
    assert.match(graphNameError('日'.repeat(81)) ?? '', /80 characters/);
  });
});

describe('formatUpdatedAt', () => {
  it('formats a timestamp', () => {
    const value = '2026-01-01T00:00:00Z';
    const expected = new Intl.DateTimeFormat(undefined, {
      dateStyle: 'medium',
      timeStyle: 'short'
    }).format(new Date(value));
    assert.equal(formatUpdatedAt(value), expected);
  });

  it('returns nothing for an unparseable timestamp', () => {
    assert.equal(formatUpdatedAt('not a date'), '');
  });
});

describe('checkToonSamples', () => {
  afterEach(() => mock.restoreAll());

  it('skips an empty batch', async () => {
    const fetch = mock.method(globalThis, 'fetch', () => {
      throw new Error('Unexpected request');
    });
    assert.deepEqual(await checkToonSamples([]), new Set());
    assert.equal(fetch.mock.callCount(), 0);
  });

  it('posts named samples without echoing content and returns unique invalid IDs', async () => {
    const samples: [string, string][] = [
      ['valid', 'total: 4.50'],
      ['bad', 'plain prose']
    ];
    mock.method(globalThis, 'fetch', async (url: string, init?: RequestInit) => {
      assert.equal(url, '/api/v1/workflows/check-toon');
      assert.equal(init?.method, 'POST');
      assert.equal(new Headers(init.headers).get('content-type'), 'application/json');
      assert.equal(init.body, '{"valid":"total: 4.50","bad":"plain prose"}');
      return Response.json({ invalid: ['bad', 'bad'] });
    });
    assert.deepEqual(await checkToonSamples(samples), new Set(['bad']));
  });

  it('rejects missing, non-array, and mixed-type invalid IDs', async () => {
    const fetch = mock.method(globalThis, 'fetch', async () => Response.json({}));
    for (const body of [{}, { invalid: 'bad' }, { invalid: ['bad', 2] }]) {
      fetch.mock.mockImplementation(async () => Response.json(body));
      await assert.rejects(checkToonSamples([['bad', 'prose']]), { kind: 'malformed' });
    }
  });

  it('reports a rejected sample check with the operation message', async () => {
    mock.method(globalThis, 'fetch', async () => Response.json({}, { status: 400 }));
    await assert.rejects(checkToonSamples([['bad', 'prose']]), {
      message: 'Could not check TOON.'
    });
  });
});
