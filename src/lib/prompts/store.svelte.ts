import { ApiError } from '../request-core.ts';
import {
  createPrompt,
  deletePrompt,
  listPrompts,
  copyName,
  validatePromptDraft,
  type SavedPrompt
} from './api.ts';

export interface PromptStoreState {
  prompts: SavedPrompt[];
  listState: 'idle' | 'loading' | 'loaded' | 'failed';
  listError: string;
  /** The saved Prompt being edited; null until the draft is saved. */
  selection: string | null;
  content: string;
  loadedName: string;
  loadedContent: string;
  saving: boolean;
  statusMessage: string;
}

export const promptStore = $state<PromptStoreState>({
  prompts: [],
  listState: 'idle',
  listError: '',
  selection: null,
  content: '',
  loadedName: '',
  loadedContent: '',
  saving: false,
  statusMessage: ''
});

export async function loadPromptList(): Promise<void> {
  promptStore.listState = 'loading';
  promptStore.listError = '';
  try {
    promptStore.prompts = await listPrompts();
    promptStore.listState = 'loaded';
  } catch (error) {
    promptStore.listState = 'failed';
    promptStore.listError =
      error instanceof ApiError ? error.message : 'Could not load Prompts. Try again.';
  }
}

export async function removePrompt(id: string): Promise<void> {
  await deletePrompt(id);
  promptStore.prompts = promptStore.prompts.filter((prompt) => prompt.id !== id);
  if (promptStore.selection === id) selectPrompt(null);
}

export function selectPrompt(selection: string | null): void {
  promptStore.selection = selection;
  const item = promptStore.prompts.find((p) => p.id === selection);
  promptStore.content = item?.latestVersion?.content ?? '';
  promptStore.loadedName = item?.name ?? '';
  promptStore.loadedContent = promptStore.content;
  promptStore.statusMessage = '';
}

export async function savePrompt(input: string): Promise<string> {
  const message = validatePromptDraft(input, promptStore.content);
  if (message) throw new Error(message);
  promptStore.saving = true;
  try {
    const name = copyName(input, promptStore.prompts);
    const saved = await createPrompt(name, promptStore.content);
    promptStore.prompts = [...promptStore.prompts, saved];
    selectPrompt(saved.id);
    promptStore.statusMessage = 'Prompt saved.';
    return saved.id;
  } catch (error) {
    throw new Error(
      error instanceof ApiError ? error.message : 'Could not save the Prompt. Try again.'
    );
  } finally {
    promptStore.saving = false;
  }
}

/** A rename reply may omit latestVersion; merging keeps the version already listed. */
export function mergePrompt(saved: SavedPrompt): void {
  promptStore.prompts = promptStore.prompts.map((p) =>
    p.id === saved.id ? { ...p, ...saved } : p
  );
}
