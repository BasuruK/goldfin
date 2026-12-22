import type { GraphNodeTone } from '../graph-model.ts';
import type { LlmUsage } from '../llm/api.ts';
import { draftFromSaved, type SavedProbe, type WorkflowProbeNode } from './api.ts';
import { draftFingerprint, type WorkflowDraft } from './draft.ts';

export type OutputParse =
  | { kind: 'json'; value: unknown; pretty: string; lines: number }
  | { kind: 'text'; reason: 'empty' | 'fenced' | 'invalid'; detail?: string };

export interface ModelPricing {
  input: number | null;
  output: number | null;
}

function nullLineIndexesFromPretty(pretty: string): number[] {
  return pretty
    .split('\n')
    .map((line, index) => (/(?:^|:\s*)null,?$/i.test(line.trim()) ? index : -1))
    .filter((index) => index >= 0);
}

/** Line indexes aligned with JSONViewer `safeStringify` output. */
export function nullLineIndexesFromValue(value: unknown): number[] {
  try {
    return nullLineIndexesFromPretty(JSON.stringify(value, null, 2));
  } catch {
    return [];
  }
}

export function parseOutput(text: string): OutputParse {
  const trimmed = text.trim();
  if (trimmed === '') return { kind: 'text', reason: 'empty' };
  if (/^\s*```/.test(text)) {
    return { kind: 'text', reason: 'fenced', detail: 'wrapped in a Markdown code fence' };
  }
  try {
    const value = JSON.parse(text) as unknown;
    const pretty = `${JSON.stringify(value, null, 2)}\n`;
    return { kind: 'json', value, pretty, lines: pretty.split('\n').length - 1 };
  } catch (error) {
    const message = error instanceof Error ? error.message : 'invalid JSON';
    const match = /position (\d+)/.exec(message);
    return {
      kind: 'text',
      reason: 'invalid',
      detail: match ? `invalid JSON at position ${match[1]}` : message
    };
  }
}

export function formatDuration(ms: number): string {
  if (ms < 1000) return `${Math.round(ms)} ms`;
  const s = ms / 1000;
  if (s < 10) return `${s.toFixed(2)} s`;
  if (s < 60) return `${s.toFixed(1)} s`;
  const totalSec = Math.round(ms / 1000);
  const m = Math.floor(totalSec / 60);
  const rem = totalSec % 60;
  return `${m} m ${String(rem).padStart(2, '0')} s`;
}

/** When a Probe finished: the time alone if that was today in local time, else the date too. */
export function formatFinishedAt(finishedAt: number, now: number): string {
  const finished = new Date(finishedAt);
  const today = new Date(now);
  const clock = { hour: '2-digit', minute: '2-digit' } as const;
  if (finished.toDateString() === today.toDateString()) {
    return finished.toLocaleTimeString([], clock);
  }
  const year = finished.getFullYear() === today.getFullYear() ? undefined : 'numeric';
  return finished.toLocaleString([], { year, month: 'short', day: 'numeric', ...clock });
}

export function formatTokens(n: number | null | undefined): string {
  if (n === null || n === undefined) return '—';
  return n.toLocaleString('en-US');
}

export function estimateCost(
  usage: LlmUsage | undefined,
  price: ModelPricing | undefined
): number | null {
  if (!usage || !price) return null;
  const { inputTokens, outputTokens } = usage;
  if (inputTokens === null || outputTokens === null) return null;
  if (price.input === null || price.output === null) return null;
  if (price.input < 0 || price.output < 0) return null;
  const inCost = (inputTokens / 1_000_000) * price.input;
  const outCost = (outputTokens / 1_000_000) * price.output;
  return inCost + outCost;
}

export function formatCost(n: number | null): string {
  if (n === null) return '—';
  if (n < 0.0001) return '<$0.0001';
  return `$${n.toFixed(4)}`;
}

export function stopReasonLabel(code: string): string {
  if (code === 'max_output_tokens' || code === 'length') return 'Output token limit';
  if (code === 'content_filter') return 'Content filter';
  return code;
}

export type NodeOutcomeTone = GraphNodeTone;

export function nodeOutcome(
  node: WorkflowProbeNode | undefined,
  notReached?: boolean
): { tone: NodeOutcomeTone; text: string } | null {
  if (notReached) return { tone: 'muted', text: 'Not reached' };
  if (!node) return null;
  if (node.status === 'failed') return { tone: 'bad', text: 'Failed' };
  const dur = formatDuration(node.durationMs);
  if (node.status === 'incomplete') return { tone: 'warn', text: `Stopped ${dur}` };
  return { tone: 'ok', text: `✓ ${dur}` };
}

export function pricingKey(connectorId: string, modelId: string): string {
  return `${connectorId}:${modelId}`;
}

const PRICING_KEY = 'goldfin.modelPricing.v1';

// eslint-disable-next-line complexity -- shape guard for localStorage
function parsePricing(value: unknown): Record<string, ModelPricing> {
  if (value === null || value === undefined) return {};
  if (typeof value !== 'object') return {};
  const record = value as Record<string, unknown>;
  const out: Record<string, ModelPricing> = {};
  for (const [key, raw] of Object.entries(record)) {
    if (typeof raw !== 'object' || raw === null) continue;
    const row = raw as Record<string, unknown>;
    const input = typeof row.input === 'number' && Number.isFinite(row.input) ? row.input : null;
    const output =
      typeof row.output === 'number' && Number.isFinite(row.output) ? row.output : null;
    out[key] = { input, output };
  }
  return out;
}

export function loadPricing(): Record<string, ModelPricing> {
  if (typeof localStorage === 'undefined') return {};
  try {
    return parsePricing(JSON.parse(localStorage.getItem(PRICING_KEY) ?? '{}'));
  } catch {
    return {};
  }
}

export function savePricing(pricing: Record<string, ModelPricing>): void {
  if (typeof localStorage === 'undefined') return;
  localStorage.setItem(PRICING_KEY, JSON.stringify(pricing));
}

export function probeFingerprint(
  draft: WorkflowDraft,
  promptVersionIds: Record<string, number>
): string {
  return `${draftFingerprint(draft)}|${JSON.stringify(promptVersionIds)}`;
}

/** A restored Probe has no fingerprint, so compare what it executed with the Workflow now. */
export function savedProbeStale(
  draft: WorkflowDraft,
  saved: SavedProbe,
  promptVersionIds: Record<string, number>
): boolean {
  const executed = {
    workflowId: saved.workflowId,
    name: saved.workflowName,
    nodes: draftFromSaved({ nodes: saved.graphNodes })
  };
  if (draftFingerprint(draft) !== draftFingerprint(executed)) return true;
  // Only nodes that ran a Prompt record its version.
  return saved.nodes.some((result) => {
    if (result.promptVersion === undefined) return false;
    const promptId = draft.nodes.find((node) => node.id === result.nodeId)?.promptId ?? '';
    return promptVersionIds[promptId] !== result.promptVersion;
  });
}

export interface SaveAndRunPlan {
  saveWorkflow: boolean;
  appendPrompts: string[];
  blocked: string | null;
  label: 'Run Probe' | 'Save and run';
  status: string;
}

// eslint-disable-next-line complexity -- branches mirror UI states
export function saveAndRunPlan(state: {
  workflowDirty: boolean;
  promptDirtyIds: string[];
  documentMissing: boolean;
  documentInvalid: string | null;
  graphInvalid: string | null;
  workflowUnsaved: boolean;
}): SaveAndRunPlan {
  if (state.documentMissing) {
    return {
      saveWorkflow: false,
      appendPrompts: [],
      blocked: 'Choose a Document to run.',
      label: 'Run Probe',
      status: 'Choose a Document to run.'
    };
  }
  if (state.documentInvalid) {
    return {
      saveWorkflow: false,
      appendPrompts: [],
      blocked: state.documentInvalid,
      label: 'Run Probe',
      status: state.documentInvalid
    };
  }
  if (state.graphInvalid) {
    return {
      saveWorkflow: false,
      appendPrompts: [],
      blocked: state.graphInvalid,
      label: 'Run Probe',
      status: state.graphInvalid
    };
  }
  const dirty = state.workflowDirty || state.promptDirtyIds.length > 0 || state.workflowUnsaved;
  const parts: string[] = [];
  if (state.workflowDirty || state.workflowUnsaved) parts.push('Workflow changes');
  for (const id of state.promptDirtyIds) parts.push(`Prompt v+1 for ${id}`);
  const status = dirty && parts.length > 0 ? `Saves ${parts.join(' and ')}, then runs.` : '';
  return {
    saveWorkflow: state.workflowDirty || state.workflowUnsaved,
    appendPrompts: [...state.promptDirtyIds],
    blocked: null,
    label: dirty ? 'Save and run' : 'Run Probe',
    status
  };
}

// eslint-disable-next-line complexity -- aggregates probe totals for the panel
export function probeSummary(
  nodes: WorkflowProbeNode[],
  pricing: Record<string, ModelPricing>,
  nodePriceKeys: Record<string, string>,
  llmCount: number
): {
  tokensIn: number | null;
  tokensOut: number | null;
  totalCost: number | null;
  pricedCount: number;
  llmCount: number;
  chip: 'stopped' | 'running' | 'ok' | 'error';
} {
  let tokensIn = 0;
  let tokensOut = 0;
  let hasInputUsage = false;
  let hasOutputUsage = false;
  let totalCost = 0;
  let anyCost = false;
  let pricedCount = 0;
  for (const node of nodes) {
    if (node.usage?.inputTokens !== null && node.usage?.inputTokens !== undefined) {
      tokensIn += node.usage.inputTokens;
      hasInputUsage = true;
    }
    if (node.usage?.outputTokens !== null && node.usage?.outputTokens !== undefined) {
      tokensOut += node.usage.outputTokens;
      hasOutputUsage = true;
    }
    const key = nodePriceKeys[node.nodeId];
    if (key && node.usage) {
      const price = pricing[key];
      if (
        price &&
        price.input !== null &&
        price.output !== null &&
        price.input >= 0 &&
        price.output >= 0
      ) {
        pricedCount += 1;
      }
      const cost = estimateCost(node.usage, pricing[key]);
      if (cost !== null) {
        totalCost += cost;
        anyCost = true;
      }
    }
  }
  let chip: 'stopped' | 'running' | 'ok' | 'error' = 'ok';
  if (nodes.some((n) => n.status === 'failed')) chip = 'error';
  else if (nodes.some((n) => n.status === 'incomplete')) chip = 'running';
  return {
    tokensIn: hasInputUsage ? tokensIn : null,
    tokensOut: hasOutputUsage ? tokensOut : null,
    totalCost: anyCost ? totalCost : null,
    pricedCount,
    llmCount,
    chip
  };
}
