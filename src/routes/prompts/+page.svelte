<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import { Button, Input, Section, Select } from '$goldfin/lib/index.js';
  import MarkdownField from '#lib/MarkdownField.svelte';
  import MasterDetailLayout from '#lib/MasterDetailLayout.svelte';
  import {
    disposePromptsPage,
    getPromptSelectItems,
    getSelectedValue,
    loadPromptList,
    markPromptDirty,
    promptStore,
    savePrompt,
    selectPrompt,
    selectPromptValue
  } from '#lib/prompts/store.svelte.js';

  // Reload the selected Prompt on mount; after that only the Select's setter selects a Prompt.
  // A $effect here re-ran on every promptStore read and overwrote the save status.
  onMount(() => {
    void loadPromptList().then(() => {
      selectPrompt(promptStore.selection);
    });
  });

  onDestroy(() => {
    disposePromptsPage();
  });

  const selectItems = $derived(getPromptSelectItems());
  const saveDisabled = $derived(promptStore.saving || promptStore.listState === 'failed');
</script>

<svelte:head>
  <title>Prompts · Goldfin</title>
</svelte:head>

<div class="prompts-page master-detail-page">
  {#if promptStore.listState === 'loading' || promptStore.listState === 'idle'}
    <header class="od-field">
      <h1 class="page-title">Prompts</h1>
      <p class="page-lead">Save system instructions and select them on LLM nodes.</p>
    </header>
    <Section title="Prompts" id="prompts-loading">
      <p class="note" role="status">Loading Prompts…</p>
    </Section>
  {:else if promptStore.listState === 'failed'}
    <header class="od-field">
      <h1 class="page-title">Prompts</h1>
      <p class="page-lead">Save system instructions and select them on LLM nodes.</p>
    </header>
    <Section title="Prompts unavailable" id="prompts-failed">
      <p class="note" role="alert">{promptStore.listError}</p>
      <Button type="button" onclick={() => loadPromptList()}>Retry</Button>
    </Section>
  {:else}
    <form
      class="prompt-form"
      onsubmit={(event) => {
        event.preventDefault();
        void savePrompt();
      }}
    >
      <MasterDetailLayout sidebarLabel="Prompt library">
        {#snippet sidebar()}
          <section class="master-detail-sidebar-section" aria-labelledby="prompts-library-title">
            <h2 class="master-detail-sidebar-title" id="prompts-library-title">Library</h2>
            <div class="prompt-toolbar">
              <Select
                label="Saved prompt"
                items={selectItems}
                bind:value={getSelectedValue, selectPromptValue}
                disabled={promptStore.saving}
              />
              <Input
                label="Prompt name"
                maxlength={80}
                required
                bind:value={promptStore.name}
                disabled={promptStore.saving}
                oninput={() => markPromptDirty()}
              />
              <Button type="submit" class="primary" disabled={saveDisabled}>
                {promptStore.saving ? 'Saving…' : 'Save prompt'}
              </Button>
            </div>
          </section>
        {/snippet}

        {#snippet main()}
          <header class="od-field">
            <h1 class="page-title">Prompts</h1>
            <p class="page-lead">Save system instructions and select them on LLM nodes.</p>
          </header>

          <Section title="Prompt content" id="prompt-content">
            <div class="field">
              <label class="label" for="prompt-content-field">System instructions</label>
              <MarkdownField
                id="prompt-content-field"
                class="prompt-editor-field"
                editable
                minRows={16}
                spellcheck={false}
                placeholder="Write system instructions in Markdown…"
                bind:value={promptStore.content}
                disabled={promptStore.saving}
                oninput={() => markPromptDirty()}
              />
            </div>
          </Section>

          {#if promptStore.saveError}
            <p class="note error" role="alert">{promptStore.saveError}</p>
          {/if}
          <p class="note" role="status">{promptStore.statusMessage}</p>
        {/snippet}
      </MasterDetailLayout>
    </form>
  {/if}
</div>

<style>
  .prompts-page {
    display: grid;
    gap: 24px;
  }

  .prompts-page:not(:has(.master-detail-layout)) {
    max-inline-size: 960px;
  }

  .prompt-form {
    display: contents;
  }

  .prompt-toolbar {
    display: grid;
    gap: 16px;
  }

  :global(.prompt-editor-field .markdown-field-body) {
    min-block-size: 20rem;
    font: 12px/1.7 var(--font-mono);
  }

  :global(.prompt-editor-field textarea.markdown-field-body) {
    resize: vertical;
  }
</style>