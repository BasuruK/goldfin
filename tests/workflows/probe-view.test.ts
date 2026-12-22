import assert from 'node:assert/strict';
import { draftFromSaved } from '../../src/lib/workflows/api.ts';
import { describe, it } from 'node:test';
import {
  estimateCost,
  formatCost,
  formatDuration,
  formatFinishedAt,
  loadPricing,
  nullLineIndexesFromValue,
  probeSummary,
  parseOutput,
  saveAndRunPlan,
  savedProbeStale,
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
describe('savedProbeStale', () => {
  // As the API returns it: optional fields omitted.
  const graphNodes = [
    { id: 'file', name: 'File', operation: 'file' as const, connectorId: '', inputNodeIds: [] },
    { id: 'n1', name: 'Extract', connectorId: 'c1', promptId: 'p1', inputNodeIds: ['file'] },
    { id: 'n2', name: 'Check', connectorId: 'c1', promptId: 'p2', inputNodeIds: ['n1'] }
  ];
  const ran = { nodeName: '', kind: 'llm', status: 'completed' as const, durationMs: 1 };
  const saved = {
    workflowId: 'w1',
    workflowName: 'Monthly',
    graphNodes,
    // n2 was not reached, so it has no result.
    nodes: [
      { ...ran, nodeId: 'file', kind: 'file' },
      { ...ran, nodeId: 'n1', promptVersion: 3 }
    ],
    documentName: 'a.pdf',
    documentSize: 1,
    durationMs: 1,
    finishedAt: 0
  };
  const draft = (name = 'Monthly', nodes = graphNodes) => ({
    workflowId: 'w1',
    name,
    nodes: draftFromSaved({ nodes })
  });
  const versions = { p1: 3, p2: 1 };

  it('is not stale when nothing changed, whatever a not-reached node Prompt is now', () => {
    assert.equal(savedProbeStale(draft(), saved, versions), false);
    assert.equal(savedProbeStale(draft(), saved, { p1: 3, p2: 9 }), false);
  });

  it('is stale when the name or graph nodes differ', () => {
    assert.equal(savedProbeStale(draft('Weekly'), saved, versions), true);
    assert.equal(savedProbeStale(draft('Monthly', graphNodes.slice(0, 2)), saved, versions), true);
  });

  it('is stale when a node that ran has a new or missing Prompt version', () => {
    assert.equal(savedProbeStale(draft(), saved, { p1: 4, p2: 1 }), true);
    assert.equal(savedProbeStale(draft(), saved, { p2: 1 }), true);
  });
});

describe('formatFinishedAt', () => {
  // Local-time constructors, so the calendar days hold in every time zone.
  const at = (year: number, day: number, hour: number, minute: number) =>
    new Date(year, 11, day, hour, minute).getTime();
  const clock = { hour: '2-digit', minute: '2-digit' } as const;
  const dated = { month: 'short', day: 'numeric', ...clock } as const;
  const expected = (value: number, options: Intl.DateTimeFormatOptions) =>
    new Intl.DateTimeFormat(undefined, options).format(value);

  it('shows only the time for a Probe that finished today', () => {
    const finished = at(2026, 22, 0, 1);
    assert.equal(formatFinishedAt(finished, at(2026, 22, 23, 59)), expected(finished, clock));
  });

  it('shows the date for a Probe that finished just before midnight yesterday', () => {
    const finished = at(2026, 21, 23, 59);
    assert.equal(formatFinishedAt(finished, at(2026, 22, 0, 1)), expected(finished, dated));
  });

  it('adds the year for the same day and month in another year', () => {
    const finished = at(2025, 22, 9, 30);
    assert.equal(
      formatFinishedAt(finished, at(2026, 22, 9, 30)),
      expected(finished, { year: 'numeric', ...dated })
    );
  });
});

describe('nullLineIndexesFromValue', () => {
  it('lists the lines that hold null', () => {
    assert.deepEqual(nullLineIndexesFromValue({ a: null, b: 1, c: null }), [1, 3]);
  });
});

describe('parseOutput invalid JSON', () => {
  it('says where the JSON breaks', () => {
    const parsed = parseOutput('{"a":1,}');
    assert.deepEqual(parsed, {
      kind: 'text',
      reason: 'invalid',
      detail: 'invalid JSON at position 7'
    });
  });

  it('keeps the parser message when it names no position', () => {
    const parsed = parseOutput('nope');
    assert.ok(parsed.kind === 'text' && parsed.detail?.includes('nope'));
  });
});

describe('loadPricing', () => {
  it('keeps only finite numeric prices', (t) => {
    const stored = '{"a":{"input":1,"output":2},"b":{"input":1,"output":"2"},"c":{"output":1e999}}';
    Object.defineProperty(globalThis, 'localStorage', {
      configurable: true,
      value: { getItem: () => stored }
    });
    t.after(() => Reflect.deleteProperty(globalThis, 'localStorage'));
    assert.deepEqual(loadPricing(), {
      a: { input: 1, output: 2 },
      b: { input: 1, output: null },
      c: { input: null, output: null }
    });
  });
});

describe('saveAndRunPlan status', () => {
  const state = {
    workflowDirty: false,
    workflowUnsaved: false,
    promptDirtyIds: [] as string[],
    documentMissing: false,
    documentInvalid: null,
    graphInvalid: null
  };

  it('names what will be saved', () => {
    const plan = saveAndRunPlan({ ...state, workflowDirty: true, promptDirtyIds: ['p1'] });
    assert.equal(plan.status, 'Saves Workflow changes and Prompt v+1 for p1, then runs.');
  });

  it('says nothing when nothing needs saving', () => {
    assert.equal(saveAndRunPlan(state).status, '');
  });
});

describe('probeSummary chip', () => {
  const chip = (...statuses: ('completed' | 'failed' | 'incomplete')[]) =>
    probeSummary(
      statuses.map((status) => ({
        nodeId: status,
        nodeName: status,
        kind: 'llm' as const,
        status,
        durationMs: 1
      })),
      {},
      {},
      statuses.length
    ).chip;

  it('reports the worst node status', () => {
    assert.equal(chip('completed', 'completed'), 'ok');
    assert.equal(chip('completed', 'incomplete'), 'running');
    assert.equal(chip('completed', 'failed'), 'error');
    assert.equal(chip('incomplete', 'failed'), 'error');
  });
});
