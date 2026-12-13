import assert from 'node:assert/strict';
import { test } from 'node:test';
import { outlines } from '../src/lib/icons.ts';

test('custom graph and navigation icons have renderable outline paths', () => {
  for (const icon of ['table', 'flow', 'pickaxe', 'flask', 'tube']) {
    assert.match(outlines.get(icon) ?? '', /^M[0-9]/, icon);
  }
});
