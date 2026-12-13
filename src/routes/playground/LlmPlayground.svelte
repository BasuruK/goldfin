<script lang="ts">
  import { onDestroy, onMount, type Snippet } from 'svelte';
  import { Button, CopyButton, Section, Spinner, Select, Switch } from '$goldfin/lib/index.js';
  import MarkdownField from '#lib/MarkdownField.svelte';
  import MasterDetailLayout from '#lib/MasterDetailLayout.svelte';
  import { connectorStore, openAddDialog } from '#lib/connectors/store.svelte.js';
  import { enabledModelIds } from '#lib/llm/api.ts';
  import {
    clearLlmResult,
    disposeLlm,
    llmStore,
    loadLlmConnectors,
    runLlm,
    selectLlmConnector,
    stopLlm
  } from '#lib/llm/store.svelte.js';
  import { loadPromptList, promptStore } from '#lib/prompts/store.svelte.js';

  let { header, input = $bindable() }: { header: Snippet; input: string } = $props();

  const NO_PROMPT_VALUE = '';
  const EMPTY_LLM_HINT = 'No text extracted — switch on Full output to inspect the response.';

  let promptSelectValue = $state(NO_PROMPT_VALUE);
  let llmViewMode = $state<'raw' | 'preview'>('raw');

  onMount(() => {
    void loadLlmConnectors();
    if (promptStore.listState !== 'loading') void loadPromptList();
  });
  onDestroy(disposeLlm);

  $effect(() => {
    if (connectorStore.saveNotice) void loadLlmConnectors();
  });

  $effect(() => {
    llmStore.promptId = promptSelectValue === NO_PROMPT_VALUE ? null : promptSelectValue;
  });

  const llmConnectorItems = $derived(
    llmStore.connectors.map((c) => ({ value: c.id, label: c.name || c.baseUrl }))
  );

  const llmModelItems = $derived(
    enabledModelIds(llmStore.connectors.find((c) => c.id === llmStore.connectorId)).map((id) => ({
      value: id,
      label: id
    }))
  );

  const promptItems = $derived([
    { value: NO_PROMPT_VALUE, label: 'No system instructions' },
    ...promptStore.prompts.map((p) => ({ value: p.id, label: p.name }))
  ]);

  const llmRunDisabled = $derived(
    llmStore.busy ||
      !input.trim() ||
      llmStore.listState !== 'loaded' ||
      !llmStore.connectorId ||
      !llmStore.modelId
  );

  const llmPaneText = $derived.by(() => {
    if (llmStore.error) return '';
    const result = llmStore.result;
    if (!result) return '';
    if (llmStore.showFullOutput) return result.fullOutput;
    if (!result.content.trim()) return EMPTY_LLM_HINT;
    return result.content;
  });

  const llmStoppedLabel = $derived(
    llmStore.result?.stopped ? `Stopped early: ${llmStore.result.stopped}` : ''
  );

  const llmPromptLabel = $derived(
    llmStore.result
      ? llmStore.result.promptVersion
        ? `Prompt v${llmStore.result.promptVersion.version}`
        : 'No prompt'
      : ''
  );

  function formatTokenCount(value: number | null | undefined): string {
    return value === null || value === undefined ? '—' : String(value);
  }

  const llmUsageLine = $derived.by(() => {
    const usage = llmStore.result?.usage;
    if (!usage) return '';
    return `Input ${formatTokenCount(usage.inputTokens)} · Output ${formatTokenCount(usage.outputTokens)} · Total ${formatTokenCount(usage.totalTokens)}`;
  });
</script>

{#snippet llmOutputActions()}
  {#if llmStore.result}
    <CopyButton text={llmPaneText} label="Copy text" />
  {/if}
{/snippet}

{#if llmStore.listState === 'loaded' && llmStore.connectors.length > 0}
  <MasterDetailLayout sidebarLabel="Configuration">
    {#snippet sidebar()}
      <section class="master-detail-sidebar-section" aria-labelledby="playground-llm-config-title">
        <h2 class="master-detail-sidebar-title" id="playground-llm-config-title">LLM</h2>
        <div class="playground-controls">
          <Select
            label="Connector"
            items={llmConnectorItems}
            bind:value={() => llmStore.connectorId, selectLlmConnector}
            disabled={llmStore.busy}
          />
          <Select
            label="Model"
            items={llmModelItems}
            bind:value={llmStore.modelId}
            disabled={llmStore.busy || llmModelItems.length === 0}
          />
          {#if promptStore.listState === 'failed'}
            <div class="playground-field-error">
              <p class="note error" role="alert">{promptStore.listError}</p>
              <Button type="button" onclick={() => loadPromptList()}>Retry</Button>
            </div>
          {:else}
            <Select
              label="Prompt"
              items={promptItems}
              bind:value={promptSelectValue}
              disabled={llmStore.busy || promptStore.listState === 'loading'}
            />
          {/if}
          <div class="field">
            <label class="label" for="llm-playground-input">Input text</label>
            <MarkdownField
              id="llm-playground-input"
              editable
              hideToolbar
              minRows={7}
              placeholder="Paste text to send to the model"
              bind:value={input}
              disabled={llmStore.busy}
              oninput={clearLlmResult}
            />
          </div>
        </div>

        <div class="playground-actions">
          <Button type="button" disabled={!llmStore.busy} onclick={() => stopLlm()}>Stop</Button>
          <Button
            type="button"
            class="primary"
            disabled={llmRunDisabled}
            aria-busy={llmStore.busy}
            onclick={() => runLlm(input)}
          >
            {llmStore.busy ? 'Running…' : 'Run'}
          </Button>
        </div>

        {#if llmStore.stoppedNotice}
          <p class="note" role="status">{llmStore.stoppedNotice}</p>
        {/if}
        {#if llmStore.error}
          <p class="note error" role="alert">{llmStore.error}</p>
        {/if}

        <Switch
          label="Full output"
          description="Show the raw provider response"
          bind:checked={llmStore.showFullOutput}
          disabled={!llmStore.result || llmStore.busy}
        />
      </section>
    {/snippet}

    {#snippet main()}
      {@render header()}
      <Section title="LLM extraction" id="playground-llm">
        <div class="playground-llm">
          <div class="playground-output" aria-busy={llmStore.busy}>
            {#if llmStore.busy}
              <div class="playground-busy" role="status">
                <Spinner tone="key" label="Running LLM" />
                <span>Running LLM…</span>
              </div>
            {/if}
            <MarkdownField
              fill
              bind:viewMode={llmViewMode}
              value={llmPaneText}
              toolbarEnd={llmOutputActions}
            />
          </div>

          {#if llmStore.result}
            <div class="playground-llm-meta">
              {#if llmStoppedLabel}
                <p class="note" role="status">{llmStoppedLabel}</p>
              {/if}
              <p class="playground-llm-detail">{llmPromptLabel}</p>
              {#if llmUsageLine}
                <p class="playground-llm-detail">{llmUsageLine}</p>
              {/if}
            </div>
          {/if}
        </div>
      </Section>
    {/snippet}
  </MasterDetailLayout>
{:else}
  <div class="playground-connector-state">
    {@render header()}
    {#if llmStore.listState === 'loading' || llmStore.listState === 'idle'}
      <Section title="Connectors" id="playground-llm-loading">
        <p class="note" role="status">Loading LLM Connectors…</p>
      </Section>
    {:else if llmStore.listState === 'failed'}
      <Section title="Connectors unavailable" id="playground-llm-failed">
        <p class="note" role="alert">{llmStore.listError}</p>
        <Button type="button" onclick={() => loadLlmConnectors()}>Retry</Button>
      </Section>
    {:else}
      <Section title="No LLM Connectors" id="playground-llm-empty">
        <p class="note">Save an LLM Connector, then return here to test it with input text.</p>
        <div class="playground-empty-actions">
          <Button type="button" class="primary" onclick={() => openAddDialog()}>
            Add connector
          </Button>
          <a class="btn" href="/connectors/">Open Connectors</a>
        </div>
      </Section>
    {/if}
  </div>
{/if}

<style>
  .playground-field-error {
    display: grid;
    gap: 8px;
  }

  .playground-llm-meta {
    display: grid;
    gap: 4px;
    flex: none;
  }

  .playground-llm-detail {
    margin: 0;
    font-family: var(--font-mono);
    font-size: 12px;
    color: var(--ufg2);
  }
</style>
