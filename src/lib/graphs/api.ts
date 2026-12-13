/**
 * Node Graphs API client. A Node Graph is stored as a Workflow, so this surface
 * reuses the Workflow client and adds only what the Node Graphs screens decide.
 */

import { malformed, requestJson } from '../request-core.ts';
import { GRAPH_NAME_MAX_RUNES } from '../graph-model.ts';
import {
  createWorkflow,
  deleteWorkflow,
  getWorkflow,
  listWorkflows,
  patchWorkflow,
  type SavedWorkflow
} from '../workflows/api.ts';

export {
  createWorkflow,
  deleteWorkflow,
  getWorkflow,
  listWorkflows,
  patchWorkflow,
  type SavedWorkflow
};

/** Blue, purple and orange folders, in list order, for a Node Graph with no picked colour. */
export const DEFAULT_FOLDER_COLORS = ['#0f55b8', '#753ab8', '#a93f0d'] as const;

const UPDATED_AT_FORMAT = new Intl.DateTimeFormat(undefined, {
  dateStyle: 'medium',
  timeStyle: 'short'
});

/** Why a Node Graph name cannot be saved, or null when it can. */
export function graphNameError(name: string): string | null {
  const trimmed = name.trim();
  if (!trimmed) return 'Enter a name for the Node Graph.';
  if ([...trimmed].length > GRAPH_NAME_MAX_RUNES) {
    return `Node Graph name must be ${GRAPH_NAME_MAX_RUNES} characters or fewer.`;
  }
  return null;
}

/** The saved timestamp for a list row, or nothing when it cannot be read. */
export function formatUpdatedAt(iso: string): string {
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? '' : UPDATED_AT_FORMAT.format(date);
}

export async function checkToonSamples(samples: [string, string][]): Promise<Set<string>> {
  if (!samples.length) return new Set();
  const { invalid } = await requestJson('/api/v1/workflows/check-toon', 'Could not check TOON.', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(Object.fromEntries(samples))
  });
  if (!Array.isArray(invalid) || !invalid.every((id) => typeof id === 'string')) throw malformed();
  return new Set(invalid);
}
