<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import {
    Button,
    CopyButton,
    FileDrop,
    Section,
    Spinner,
    Select,
    Switch
  } from '$goldfin/lib/index.js';
  import ConnectorDialog from '#lib/connectors/ConnectorDialog.svelte';
  import { AZURE_FOUNDRY_PROVIDER_TYPE, providerByType } from '#lib/connectors/api.ts';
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
  import { DOCUMENT_ACCEPT, MAX_DOCUMENT_BYTES, validateDocument } from '#lib/ocr/documents.js';
  import {
    analyzeDocument,
    clearOcrExtraction,
    disposePlayground,
    downloadExtraction,
    loadOcrConnectors,
    playgroundStore,
    selectOcrConnector,
    stopAnalyze
  } from '#lib/ocr/store.svelte.js';
  import { loadPromptList, promptStore } from '#lib/prompts/store.svelte.js';

  const NO_PROMPT_VALUE = '';
  const EMPTY_LLM_HINT =
    'No text extracted — switch on Full output to inspect the response.';

  let promptSelectValue = $state(NO_PROMPT_VALUE);
  let lastOcrConnectorId = $state('');
  let lastLlmConnectorId = $state('');

  onMount(() => {
    void loadOcrConnectors();
    void loadLlmConnectors();
    void loadPromptList();
  });

  onDestroy(() => {
    connectorStore.saveNotice = '';
    disposePlayground();
    disposeLlm();
  });

  const connectorItems = $derived(
    playgroundStore.connectors.map(c => {
      const base = c.name || c.baseUrl;
      const provider = providerByType(c.providerType).label;
      return { value: c.id, label: `${base} · ${provider}` };
    })
  );

  const selectedOcrConnector = $derived(
    playgroundStore.connectors.find(c => c.id === playgroundStore.connectorId)
  );

  const showOcrModelSelect = $derived(selectedOcrConnector?.providerType === AZURE_FOUNDRY_PROVIDER_TYPE);

  const ocrModelItems = $derived(
    enabledModelIds(selectedOcrConnector).map(id => ({ value: id, label: id }))
  );

  $effect(() => {
    if (connectorStore.saveNotice) {
      void loadOcrConnectors();
      void loadLlmConnectors();
    }
  });

  $effect(() => {
    if (playgroundStore.busy) return;
    const file = playgroundStore.document;
    playgroundStore.documentError = file ? (validateDocument(file) ?? '') : '';
  });

  $effect(() => {
    llmStore.promptId = promptSelectValue === NO_PROMPT_VALUE ? null : promptSelectValue;
  });

  function resetWhenOcrInputChanges(connectorId: string, document: File | null): void {
    void connectorId;
    void document;
    clearOcrExtraction();
    clearLlmResult();
  }

  $effect(() => {
    resetWhenOcrInputChanges(playgroundStore.connectorId, playgroundStore.document);
  });

  $effect(() => {
    const connectorId = playgroundStore.connectorId;
    if (connectorId === lastOcrConnectorId) return;
    lastOcrConnectorId = connectorId;
    if (connectorId) selectOcrConnector(connectorId);
  });

  $effect(() => {
    if (playgroundStore.extraction === null) clearLlmResult();
  });

  $effect(() => {
    const connectorId = llmStore.connectorId;
    if (connectorId === lastLlmConnectorId) return;
    lastLlmConnectorId = connectorId;
    if (connectorId) selectLlmConnector(connectorId);
  });

  const probeBusy = $derived(playgroundStore.busy || llmStore.busy);

  const analyzeDisabled = $derived(
    probeBusy
    || !playgroundStore.connectorId
    || !playgroundStore.document
    || Boolean(playgroundStore.documentError)
    || (showOcrModelSelect && !playgroundStore.modelId)
  );

  const extractionText = $derived(playgroundStore.extraction?.content ?? '');

  const llmConnectorItems = $derived(
    llmStore.connectors.map(c => ({ value: c.id, label: c.name || c.baseUrl }))
  );

  const llmModelItems = $derived(
    enabledModelIds(llmStore.connectors.find(c => c.id === llmStore.connectorId)).map(id => ({
      value: id,
      label: id
    }))
  );

  const promptItems = $derived([
    { value: NO_PROMPT_VALUE, label: 'No system instructions' },
    ...promptStore.prompts.map(p => ({ value: p.id, label: p.name }))
  ]);

  const llmRunDisabled = $derived(
    probeBusy
    || !extractionText.trim()
    || llmStore.listState !== 'loaded'
    || !llmStore.connectorId
    || !llmStore.modelId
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
      ? (llmStore.result.promptVersion
        ? `Prompt v${llmStore.result.promptVersion.version}`
        : 'No prompt')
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

<svelte:head>
  <title>OCR Playground · Goldfin</title>
</svelte:head>

<div class="playground-page">
  <header class="playground-head od-field">
    <h1 class="page-title">OCR Playground</h1>
    <p class="page-lead">
      Run one Document through a saved Azure OCR Connector and inspect the extracted text.
    </p>
  </header>

  {#if connectorStore.saveNotice}
    <p class="note" role="status">{connectorStore.saveNotice}</p>
  {/if}

  {#if playgroundStore.listState === 'loading' || playgroundStore.listState === 'idle'}
    <Section title="Connectors" id="playground-loading">
      <p class="note" role="status">Loading Azure OCR Connectors…</p>
    </Section>
  {:else if playgroundStore.listState === 'failed'}
    <Section title="Connectors unavailable" id="playground-failed">
      <p class="note" role="alert">{playgroundStore.listError}</p>
      <Button type="button" onclick={() => loadOcrConnectors()}>Retry</Button>
    </Section>
  {:else if playgroundStore.connectors.length === 0}
    <Section title="No Azure OCR Connectors" id="playground-empty">
      <p class="note">
        Save an Azure Document Intelligence or Azure Foundry Connector, then return here to analyze a Document.
      </p>
      <div class="playground-empty-actions">
        <Button type="button" class="primary" onclick={() => openAddDialog()}>Add connector</Button>
        <a class="btn" href="/connectors/">Open Connectors</a>
      </div>
    </Section>
  {:else}
    <div class="playground-layout">
      <div class="playground-main">
        <Section title="Extraction" id="playground-extraction">
          <div class="playground-extraction">
            <dl class="playground-stats">
              <div>
                <dt>Status</dt>
                <dd>{playgroundStore.statusLabel}{playgroundStore.statusHint ? ` — ${playgroundStore.statusHint}` : ''}</dd>
              </div>
              <div>
                <dt>Document</dt>
                <dd>{playgroundStore.extraction?.sourceName ?? '—'}</dd>
              </div>
              <div>
                <dt>Pages</dt>
                <dd>{playgroundStore.extraction ? playgroundStore.extraction.pages : 0}</dd>
              </div>
              <div>
                <dt>Characters</dt>
                <dd>{playgroundStore.extraction ? playgroundStore.extraction.characters.toLocaleString() : '0'}</dd>
              </div>
              <div>
                <dt>Elapsed</dt>
                <dd>{playgroundStore.extraction ? `${playgroundStore.extraction.elapsedSeconds}s` : '0s'}</dd>
              </div>
            </dl>

            <div class="playground-output" aria-busy={playgroundStore.busy}>
              {#if playgroundStore.busy}
                <div class="playground-busy" role="status">
                  <Spinner tone="key" label="Running OCR" />
                  <span>Running OCR…</span>
                </div>
              {/if}
              <pre class="playground-text">{extractionText}</pre>
            </div>

            {#if playgroundStore.extraction}
              <div class="playground-export">
                <CopyButton text={extractionText} label="Copy text" />
                <Button
                  type="button"
                  onclick={() => downloadExtraction()}
                >
                  Download .txt
                </Button>
              </div>
            {/if}
          </div>
        </Section>

        <Section title="LLM extraction" id="playground-llm">
          {#if llmStore.listState === 'loading' || llmStore.listState === 'idle'}
            <p class="note" role="status">Loading LLM Connectors…</p>
          {:else if llmStore.listState === 'failed'}
            <p class="note error" role="alert">{llmStore.listError}</p>
            <Button type="button" onclick={() => loadLlmConnectors()}>Retry</Button>
          {:else if llmStore.connectors.length === 0}
            <p class="note">
              Save an LLM Connector, then return here to run the extraction through a Prompt.
            </p>
            <div class="playground-empty-actions">
              <Button type="button" class="primary" onclick={() => openAddDialog()}>Add connector</Button>
              <a class="btn" href="/connectors/">Open Connectors</a>
            </div>
          {:else}
            <div class="playground-llm">
              <div class="playground-output" aria-busy={llmStore.busy}>
                {#if llmStore.busy}
                  <div class="playground-busy" role="status">
                    <Spinner tone="key" label="Running LLM" />
                    <span>Running LLM…</span>
                  </div>
                {/if}
                <pre class="playground-text">{llmPaneText}</pre>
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
                <CopyButton text={llmPaneText} label="Copy text" />
              {/if}
            </div>
          {/if}
        </Section>
      </div>

      <aside class="playground-sidebar" aria-label="Configuration">
        <section class="playground-sidebar-section" aria-labelledby="playground-ocr-config-title">
          <h2 class="playground-sidebar-title" id="playground-ocr-config-title">OCR</h2>
          <div class="playground-controls">
            <Select
              label="Connector"
              items={connectorItems}
              bind:value={playgroundStore.connectorId}
              disabled={probeBusy}
            />
            {#if showOcrModelSelect}
              <Select
                label="Model"
                items={ocrModelItems}
                bind:value={playgroundStore.modelId}
                disabled={probeBusy || ocrModelItems.length === 0}
              />
            {/if}
            <FileDrop
              bind:file={playgroundStore.document}
              accept={DOCUMENT_ACCEPT}
              label="Document"
              name="Select a document"
              disabled={probeBusy}
              description={`PDF, JPEG, PNG, or DOCX · up to ${Math.round(MAX_DOCUMENT_BYTES / 1_000_000)} MB`}
            />
            {#if playgroundStore.documentError}
              <p class="note error" role="alert">{playgroundStore.documentError}</p>
            {/if}
          </div>

          <div class="playground-actions">
            <Button type="button" disabled={!playgroundStore.busy} onclick={() => stopAnalyze()}>Stop</Button>
            <Button
              type="button"
              class="primary"
              disabled={analyzeDisabled}
              aria-busy={playgroundStore.busy}
              onclick={() => analyzeDocument()}
            >
              {playgroundStore.busy ? 'Analyzing…' : 'Analyze'}
            </Button>
          </div>

          {#if playgroundStore.stoppedNotice}
            <p class="note" role="status">{playgroundStore.stoppedNotice}</p>
          {/if}
          {#if playgroundStore.error}
            <p class="note error" role="alert">{playgroundStore.error}</p>
          {/if}
        </section>

        {#if llmStore.listState === 'loaded' && llmStore.connectors.length > 0}
          <section class="playground-sidebar-section" aria-labelledby="playground-llm-config-title">
            <h2 class="playground-sidebar-title" id="playground-llm-config-title">LLM</h2>
            <div class="playground-controls">
              <Select
                label="Connector"
                items={llmConnectorItems}
                bind:value={llmStore.connectorId}
                disabled={probeBusy}
              />
              <Select
                label="Model"
                items={llmModelItems}
                bind:value={llmStore.modelId}
                disabled={probeBusy || llmModelItems.length === 0}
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
                  disabled={probeBusy || promptStore.listState === 'loading'}
                />
              {/if}
            </div>

            <div class="playground-actions">
              <Button type="button" disabled={!llmStore.busy} onclick={() => stopLlm()}>Stop</Button>
              <Button
                type="button"
                class="primary"
                disabled={llmRunDisabled}
                aria-busy={llmStore.busy}
                onclick={() => runLlm(extractionText)}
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
              disabled={!llmStore.result || probeBusy}
            />
          </section>
        {/if}
      </aside>
    </div>
  {/if}
</div>

<ConnectorDialog />

<style>
  .playground-page {
    display: grid;
    gap: 24px;
    container-type: inline-size;
  }

  .playground-layout {
    display: grid;
    grid-template-columns: minmax(0, 1fr) min(360px, 100%);
    gap: 24px;
    align-items: start;
  }

  @container (max-width: 760px) {
    .playground-layout {
      grid-template-columns: minmax(0, 1fr);
    }
  }

  .playground-main {
    display: grid;
    gap: 24px;
    min-inline-size: 0;
  }

  .playground-sidebar {
    display: grid;
    gap: 24px;
    padding: 16px;
    border: 1px solid var(--uline);
    border-radius: 8px;
    background: var(--usurf);
    align-self: start;
    position: static;
    max-block-size: none;
    overflow-y: visible;
  }

  @container (min-width: 761px) {
    .playground-sidebar {
      position: sticky;
      inset-block-start: 16px;
      max-block-size: calc(100dvh - var(--h-topbar) - 32px);
      overflow-y: auto;
      overscroll-behavior: contain;
    }
  }

  .playground-sidebar-section {
    display: grid;
    gap: 16px;
  }

  .playground-sidebar-section + .playground-sidebar-section {
    padding-block-start: 24px;
    border-block-start: 1px solid var(--uline);
  }

  .playground-sidebar-title {
    margin: 0;
    font: 600 13px/1.3 var(--font-ui);
    color: var(--ufg2);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }

  .playground-controls {
    display: grid;
    gap: 16px;
  }

  .playground-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
    justify-content: flex-end;
  }

  .playground-empty-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
  }

  .playground-extraction,
  .playground-llm {
    display: grid;
    gap: 16px;
  }

  .playground-field-error {
    display: grid;
    gap: 8px;
  }

  .playground-llm-meta {
    display: grid;
    gap: 4px;
  }

  .playground-llm-detail {
    margin: 0;
    font-family: var(--font-mono);
    font-size: 12px;
    color: var(--ufg2);
  }

  .playground-stats {
    display: grid;
    gap: 8px;
  }

  .playground-stats div {
    display: flex;
    justify-content: space-between;
    gap: 12px;
  }

  .playground-stats dt {
    margin: 0;
    color: var(--ufg3);
    font-size: 13px;
  }

  .playground-stats dd {
    margin: 0;
    font-family: var(--font-mono);
    font-size: 12px;
    color: var(--ufg);
  }

  .playground-busy {
    display: flex;
    align-items: center;
    gap: 10px;
    font-size: 13px;
    color: var(--ufg2);
  }

  .playground-output {
    display: flex;
    flex-direction: column;
    gap: 12px;
    position: relative;
    border: 1px solid var(--uline);
    border-radius: 8px;
    background: var(--usurf);
    min-block-size: 12rem;
    padding: 16px;
  }

  .playground-text {
    margin: 0;
    font-family: var(--font-mono);
    font-size: 12px;
    line-height: 1.55;
    color: var(--ufg);
    white-space: pre-wrap;
    word-break: break-word;
  }

  .playground-export {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
    align-items: flex-start;
  }

  .note.error {
    color: var(--bad);
  }
</style>
