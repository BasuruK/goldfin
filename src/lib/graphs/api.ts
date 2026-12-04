/**
 * Node Graphs API client. A Node Graph is stored as a Workflow, so this surface
 * reuses the Workflow client and adds only what the Node Graphs screens decide.
 */

import {
  createWorkflow,
  deleteWorkflow,
  getWorkflow,
  listWorkflows,
  type SavedWorkflow
} from '../workflows/api.ts';

export { createWorkflow, deleteWorkflow, getWorkflow, listWorkflows, type SavedWorkflow };

/** Mirrors the Workflow name rule in internal/workflow/workflow.go. */
const MAX_NAME_RUNES = 80;

const UPDATED_AT_FORMAT = new Intl.DateTimeFormat('en-GB', { dateStyle: 'medium', timeStyle: 'short' });

/** Why a Node Graph name cannot be saved, or null when it can. */
export function graphNameError(name: string): string | null {
  const trimmed = name.trim();
  if (!trimmed) return 'Enter a name for the Node Graph.';
  if ([...trimmed].length > MAX_NAME_RUNES) return 'Node Graph name must be 80 characters or fewer.';
  return null;
}

/** The saved timestamp for a list row, or nothing when it cannot be read. */
export function formatUpdatedAt(iso: string): string {
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? '' : UPDATED_AT_FORMAT.format(date);
}
