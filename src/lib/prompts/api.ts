/**
 * Prompt API client. The editor creates a Prompt. Workflows keep their existing references.
 */

import { isJsonRecord, malformed, requestJson, requestNoContent } from '../request-core.ts';

const PROMPTS_PATH = '/api/v1/prompts';
const REJECTED = 'The Prompt was rejected.';

interface PromptVersion {
  id: string;
  version: number;
  content: string;
  createdAt: string;
}

export interface SavedPrompt {
  id: string;
  name: string;
  createdAt: string;
  color?: string;
  latestVersion?: PromptVersion;
}

/** Create returns the first version; list and rename may omit it. */
type SavedPromptWithVersion = SavedPrompt & { latestVersion: PromptVersion };

function parseVersion(value: unknown): PromptVersion {
  if (!isJsonRecord(value)) throw malformed();
  const { id, version, content, createdAt } = value;
  if (
    typeof id !== 'string' ||
    typeof version !== 'number' ||
    typeof content !== 'string' ||
    typeof createdAt !== 'string'
  ) {
    throw malformed();
  }
  return { id, version, content, createdAt };
}

/** A missing `latestVersion` stays missing; a mis-shaped one makes the whole reply malformed. */
function parsePrompt(value: unknown): SavedPrompt {
  if (!isJsonRecord(value)) throw malformed();
  const { id, name, color, createdAt, latestVersion } = value;
  if (typeof id !== 'string' || typeof name !== 'string' || typeof createdAt !== 'string') {
    throw malformed();
  }
  if (color !== undefined && (typeof color !== 'string' || !/^#[0-9a-f]{6}$/.test(color)))
    throw malformed();
  const prompt: SavedPrompt = { id, name, createdAt };
  if (color !== undefined) prompt.color = color;
  if (latestVersion !== undefined) prompt.latestVersion = parseVersion(latestVersion);
  return prompt;
}

function parsePromptWithVersion(value: unknown): SavedPromptWithVersion {
  const { latestVersion, ...prompt } = parsePrompt(value);
  if (!latestVersion) throw malformed();
  return { ...prompt, latestVersion };
}

export function validatePromptDraft(name: string, content: string): string | null {
  const trimmed = name.trim();
  if (!trimmed) return 'Enter a Prompt name before saving.';
  if ([...trimmed].length > 80) return 'Prompt name must be 80 characters or fewer.';
  // The API caps content in UTF-8 bytes; `.length` counts UTF-16 code units.
  if (new TextEncoder().encode(content).length > 512 * 1024) return 'Prompt content is too large.';
  return null;
}

/** A copy continues the visible name sequence even when its source is itself a copy. */
export function copyName(input: string, prompts: SavedPrompt[]): string {
  const name = input.trim();
  const names = new Set(prompts.map((prompt) => prompt.name.toLowerCase()));
  if (!names.has(name.toLowerCase())) return name;
  const match = /^(.+)_v([0-9]{1,12})$/i.exec(name);
  const base = match?.[1] ?? name;
  let version = match?.[2] ? Number(match[2]) + 1 : 2;
  for (;;) {
    const suffix = '_v' + version;
    const candidate = [...base].slice(0, 80 - suffix.length).join('') + suffix;
    if (!names.has(candidate.toLowerCase())) return candidate;
    version++;
  }
}

export async function listPrompts(): Promise<SavedPrompt[]> {
  const { prompts } = await requestJson(PROMPTS_PATH, REJECTED);
  if (!Array.isArray(prompts)) throw malformed();
  return prompts.map(parsePrompt);
}

export async function createPrompt(name: string, content: string): Promise<SavedPromptWithVersion> {
  const record = await requestJson(PROMPTS_PATH, REJECTED, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json; charset=utf-8' },
    body: JSON.stringify({ name: name.trim(), content })
  });
  return parsePromptWithVersion(record);
}

export async function patchPrompt(
  promptId: string,
  patch: { name?: string; color?: string }
): Promise<SavedPrompt> {
  const record = await requestJson(`${PROMPTS_PATH}/${encodeURIComponent(promptId)}`, REJECTED, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json; charset=utf-8' },
    body: JSON.stringify({ name: patch.name?.trim(), color: patch.color })
  });
  return parsePrompt(record);
}

export async function deletePrompt(promptId: string): Promise<void> {
  await requestNoContent(`${PROMPTS_PATH}/${encodeURIComponent(promptId)}`, REJECTED, {
    method: 'DELETE'
  });
}
