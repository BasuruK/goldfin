<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import { beforeNavigate, goto } from '$app/navigation';
  import { page } from '$app/state';
  import { Button, ConfirmDialog, Input, Section } from '$goldfin/lib/index.js';
  import MarkdownField from '#lib/MarkdownField.svelte';
  import { copyName } from '#lib/prompts/api.ts';
  import {
    loadPromptList,
    promptStore,
    savePrompt,
    selectPrompt
  } from '#lib/prompts/store.svelte.js';

  let ready = $state(false);
  let missing = $state(false);
  let disposed = false;

  async function openEditor() {
    const id = page.url.searchParams.get('id');
    await loadPromptList();
    if (disposed || promptStore.listState === 'failed') return;
    if (id !== null) {
      missing = !promptStore.prompts.some((prompt) => prompt.id === id);
      if (missing) return;
    }
    selectPrompt(id);
    ready = true;
  }

  onMount(() => {
    void openEditor();
  });
  onDestroy(() => {
    disposed = true;
  });

  beforeNavigate((navigation) => {
    if (!ready) return;
    const dirty = promptStore.content !== promptStore.loadedContent;
    if (
      promptStore.saving ||
      (dirty && (navigation.willUnload || !window.confirm('Discard unsaved Prompt changes?')))
    ) {
      navigation.cancel();
    }
  });

  let naming = $state(false);
  let name = $state('');
  const suggested = $derived(copyName(name, promptStore.prompts));

  async function submit() {
    const id = await savePrompt(name);
    await goto('/prompts/editor/?id=' + encodeURIComponent(id), { replaceState: true });
  }
</script>

<svelte:head>
  <title>Prompts · Goldfin</title>
</svelte:head>

<div class="prompts-page" class:ready>
  {#if !ready}
    <header class="od-field">
      <a href="/prompts/">← Prompt library</a>
      <h1 class="page-title">Prompt editor</h1>
    </header>
    {#if missing}
      <p class="note error" role="alert">This Prompt is no longer available.</p>
    {:else if promptStore.listState === 'failed'}
      <p class="note error" role="alert">{promptStore.listError}</p>
      <Button onclick={openEditor}>Retry</Button>
    {:else}
      <p class="note" role="status">Loading Prompt…</p>
    {/if}
  {:else}
    <header class="prompts-main-head">
      <a href="/prompts/">← Prompt library</a>
      <h1 class="page-title">{promptStore.loadedName || 'New prompt'}</h1>
    </header>
    <Section title="Prompt content" id="prompt-content">
      <div class="prompt-toolbar">
        <label class="label" for="prompt-content-field">System instructions</label>
        {#if promptStore.statusMessage}<span role="status">{promptStore.statusMessage}</span>{/if}
        <Button
          type="button"
          class="primary"
          disabled={promptStore.saving}
          onclick={() => {
            name = promptStore.loadedName;
            naming = true;
          }}
        >
          {promptStore.selection ? 'Save as new prompt' : 'Save prompt'}
        </Button>
      </div>
      <MarkdownField
        id="prompt-content-field"
        class="prompt-editor-field"
        editable
        fill
        spellcheck={false}
        placeholder="Write system instructions in Markdown…"
        bind:value={promptStore.content}
        disabled={promptStore.saving}
        oninput={() => {
          promptStore.statusMessage = '';
        }}
      />
    </Section>
    <ConfirmDialog
      bind:open={naming}
      title="Save a new Prompt"
      action="Create prompt"
      icon="file"
      description={promptStore.selection
        ? 'This creates a separate Prompt in your library. The original and its Workflows stay unchanged.'
        : 'Choose a name for this Prompt in your library.'}
      onConfirm={submit}
    >
      <Input label="Prompt name" required bind:value={name} disabled={promptStore.saving} />
      {#if suggested !== name.trim()}<p role="status">
          This name is taken. Saving as <strong>{suggested}</strong>.
        </p>{/if}
    </ConfirmDialog>
  {/if}
</div>

<style>
  :global(.view):has(.prompts-page.ready) {
    max-inline-size: none;
    block-size: 100%;
    grid-template-rows: minmax(0, 1fr);
  }
  .prompts-page {
    display: grid;
    grid-template-rows: auto minmax(0, 1fr);
    align-content: start;
    gap: 24px;
  }

  .prompts-main-head {
    overflow-wrap: anywhere;
  }
  a {
    color: var(--ufg2);
    text-decoration: none;
    justify-self: start;
  }
  @media (hover: hover) and (pointer: fine) {
    a:hover {
      color: var(--ufg);
      text-decoration: underline;
    }
  }

  .prompt-toolbar {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 12px;
    margin-block-end: 8px;
  }
  .prompt-toolbar label {
    margin-inline-end: auto;
  }
  .prompts-page,
  .prompts-page :global([id='prompt-content']) {
    min-inline-size: 0;
    grid-template-columns: minmax(0, 1fr);
  }
  strong {
    overflow-wrap: anywhere;
  }
  .prompts-page :global(.section) {
    display: grid;
    grid-template-rows: auto auto minmax(13rem, 1fr);
    margin-block-end: 0;
  }
  :global(.prompt-editor-field .markdown-field-body) {
    font: 12px/1.7 var(--font-mono);
  }
</style>
