import assert from 'node:assert/strict';
import test from 'node:test';
import { renderMarkdown } from '../src/lib/markdown.ts';

test('renderMarkdown removes raw script tags', () => {
  const html = renderMarkdown('Hello <script>alert(1)</script>');
  assert.equal(html.includes('<script'), false);
  assert.match(html, /Hello/);
});

test('renderMarkdown renders GFM tables', () => {
  const html = renderMarkdown('| A | B |\n| --- | --- |\n| 1 | 2 |');
  assert.match(html, /<table/i);
  assert.match(html, /1/);
  assert.match(html, /2/);
});