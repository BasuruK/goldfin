import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { formatUpdatedAt, graphNameError } from '../../src/lib/graphs/api.ts';

describe('graphNameError', () => {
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
    assert.notEqual(formatUpdatedAt('2026-01-01T00:00:00Z'), '');
  });

  it('returns nothing for an unparseable timestamp', () => {
    assert.equal(formatUpdatedAt('not a date'), '');
  });
});
