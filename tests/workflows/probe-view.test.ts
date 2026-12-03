import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import {
  estimateCost,
  formatCost,
  formatDuration,
  parseOutput,
  saveAndRunPlan,
  stopReasonLabel
} from '../../src/lib/workflows/probe-view.ts';

describe('parseOutput', () => {
  it('treats fenced JSON as text', () => {
    const parsed = parseOutput('```json\n{"a":1}\n```');
    assert.deepEqual(parsed, {
      kind: 'text',
      reason: 'fenced',
      detail: 'wrapped in a Markdown code fence'
    });
  });

  it('treats whitespace as empty', () => {
    const parsed = parseOutput('   \n');
    assert.deepEqual(parsed, { kind: 'text', reason: 'empty' });
  });
});

describe('formatDuration', () => {
  it('formats boundary values', () => {
    assert.equal(formatDuration(999), '999 ms');
    assert.equal(formatDuration(1000), '1.00 s');
    assert.equal(formatDuration(9999), '10.00 s');
    assert.equal(formatDuration(10000), '10.0 s');
    assert.equal(formatDuration(59999), '60.0 s');
    assert.equal(formatDuration(60000), '1 m 00 s');
    assert.equal(formatDuration(64000), '1 m 04 s');
    assert.equal(formatDuration(119999), '2 m 00 s');
  });
});

describe('formatCost', () => {
  it('floors tiny costs', () => {
    assert.equal(formatCost(0.00005), '<$0.0001');
    assert.equal(formatCost(0.005), '$0.0050');
  });

  it('estimates from usage', () => {
    const cost = estimateCost(
      { inputTokens: 1433, outputTokens: 320, totalTokens: 1753 },
      { input: 1.25, output: 10 }
    );
    assert.ok(cost !== null && Math.abs(cost - 0.005) < 0.0001);
  });
});

describe('stopReasonLabel', () => {
  it('maps known codes and passes through unknown', () => {
    assert.equal(stopReasonLabel('max_output_tokens'), 'Output token limit');
    assert.equal(stopReasonLabel('custom'), 'custom');
  });
});

describe('saveAndRunPlan', () => {
  it('blocks without document', () => {
    const plan = saveAndRunPlan({
      workflowDirty: false,
      promptDirtyIds: [],
      documentMissing: true,
      documentInvalid: null,
      graphInvalid: null,
      workflowUnsaved: false
    });
    assert.equal(plan.blocked, 'Choose a Document to run.');
  });
});

describe('rune length', () => {
  it('counts composed and decomposed runes', () => {
    const composed = 'é';
    const decomposed = 'e\u0301';
    assert.equal([...composed].length, 1);
    assert.equal([...decomposed].length, 2);
  });
});