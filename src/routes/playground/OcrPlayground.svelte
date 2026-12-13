<script lang="ts">
  import { onDestroy, onMount, type Snippet } from 'svelte';
  import { Button, CopyButton, FileDrop, Section, Spinner, Select } from '$goldfin/lib/index.js';
  import MarkdownField from '#lib/MarkdownField.svelte';
  import MasterDetailLayout from '#lib/MasterDetailLayout.svelte';
  import { AZURE_FOUNDRY_PROVIDER_TYPE, providerByType } from '#lib/connectors/api.ts';
  import { connectorStore, openAddDialog } from '#lib/connectors/store.svelte.js';
  import { enabledModelIds } from '#lib/llm/api.ts';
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

  let { header, onUseInLlm }: { header: Snippet; onUseInLlm: (input: string) => void } = $props();
  let ocrViewMode = $state<'raw' | 'preview'>('raw');

  onMount(() => {
    void loadOcrConnectors();
  });
  onDestroy(disposePlayground);

  const connectorItems = $derived(
    playgroundStore.connectors.map((c) => {
      const base = c.name || c.baseUrl;
      const provider = providerByType(c.providerType).label;
      return { value: c.id, label: `${base} · ${provider}` };
    })
  );

  const selectedOcrConnector = $derived(
    playgroundStore.connectors.find((c) => c.id === playgroundStore.connectorId)
  );

  const showOcrModelSelect = $derived(
    selectedOcrConnector?.providerType === AZURE_FOUNDRY_PROVIDER_TYPE
  );

  const ocrModelItems = $derived(
    enabledModelIds(selectedOcrConnector).map((id) => ({ value: id, label: id }))
  );

  $effect(() => {
    if (connectorStore.saveNotice) void loadOcrConnectors();
  });

  $effect(() => {
    if (playgroundStore.busy) return;
    const file = playgroundStore.document;
    playgroundStore.documentError = file ? (validateDocument(file) ?? '') : '';
  });

  function setDocument(file: File | null): void {
    playgroundStore.document = file;
    clearOcrExtraction();
  }

  function setConnector(connectorId: string): void {
    selectOcrConnector(connectorId);
    clearOcrExtraction();
  }

  const analyzeDisabled = $derived(
    playgroundStore.busy ||
      !playgroundStore.connectorId ||
      !playgroundStore.document ||
      Boolean(playgroundStore.documentError) ||
      (showOcrModelSelect && !playgroundStore.modelId)
  );

  const extractionText = $derived(playgroundStore.extraction?.content ?? '');
</script>

{#snippet extractionOutputActions()}
  {#if playgroundStore.extraction}
    {#if extractionText.trim()}
      <Button type="button" onclick={() => onUseInLlm(extractionText)}>Use in LLM</Button>
    {/if}
    <CopyButton text={extractionText} label="Copy text" />
    <Button type="button" onclick={() => downloadExtraction()}>Download .txt</Button>
  {/if}
{/snippet}

{#if playgroundStore.listState === 'loaded' && playgroundStore.connectors.length > 0}
  <MasterDetailLayout sidebarLabel="Configuration">
    {#snippet sidebar()}
      <section class="master-detail-sidebar-section" aria-labelledby="playground-ocr-config-title">
        <h2 class="master-detail-sidebar-title" id="playground-ocr-config-title">OCR</h2>
        <div class="playground-controls">
          <Select
            label="Connector"
            items={connectorItems}
            bind:value={() => playgroundStore.connectorId, setConnector}
            disabled={playgroundStore.busy}
          />
          {#if showOcrModelSelect}
            <Select
              label="Model"
              items={ocrModelItems}
              bind:value={playgroundStore.modelId}
              disabled={playgroundStore.busy || ocrModelItems.length === 0}
            />
          {/if}
          <FileDrop
            bind:file={() => playgroundStore.document, setDocument}
            accept={DOCUMENT_ACCEPT}
            label="Document"
            name="Select a document"
            disabled={playgroundStore.busy}
            description={`PDF, JPEG, PNG, or DOCX · up to ${Math.round(MAX_DOCUMENT_BYTES / 1_000_000)} MB`}
          />
          {#if playgroundStore.documentError}
            <p class="note error" role="alert">{playgroundStore.documentError}</p>
          {/if}
        </div>

        <div class="playground-actions">
          <Button type="button" disabled={!playgroundStore.busy} onclick={() => stopAnalyze()}>
            Stop
          </Button>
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

      <section class="master-detail-sidebar-section" aria-labelledby="playground-ocr-details-title">
        <h2 class="master-detail-sidebar-title" id="playground-ocr-details-title">
          Document details
        </h2>
        <dl class="playground-stats">
          <div>
            <dt>Status</dt>
            <dd>
              {playgroundStore.statusLabel}{playgroundStore.statusHint
                ? ` — ${playgroundStore.statusHint}`
                : ''}
            </dd>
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
            <dd>
              {playgroundStore.extraction
                ? playgroundStore.extraction.characters.toLocaleString()
                : '0'}
            </dd>
          </div>
          <div>
            <dt>Elapsed</dt>
            <dd>
              {playgroundStore.extraction ? `${playgroundStore.extraction.elapsedSeconds}s` : '0s'}
            </dd>
          </div>
        </dl>
      </section>
    {/snippet}

    {#snippet main()}
      {@render header()}
      <Section title="Extraction" id="playground-extraction">
        <div class="playground-extraction">
          <div class="playground-output" aria-busy={playgroundStore.busy}>
            {#if playgroundStore.busy}
              <div class="playground-busy" role="status">
                <Spinner tone="key" label="Running OCR" />
                <span>Running OCR…</span>
              </div>
            {/if}
            <MarkdownField
              fill
              bind:viewMode={ocrViewMode}
              value={extractionText}
              toolbarEnd={extractionOutputActions}
            />
          </div>
        </div>
      </Section>
    {/snippet}
  </MasterDetailLayout>
{:else}
  <div class="playground-connector-state">
    {@render header()}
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
          Save an Azure Document Intelligence or Azure Foundry Connector, then return here to
          analyze a Document.
        </p>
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
  .playground-stats {
    display: grid;
    gap: 8px;
    flex: none;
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
    min-width: 0;
    text-align: end;
    overflow-wrap: anywhere;
    font-family: var(--font-mono);
    font-size: 12px;
    color: var(--ufg);
  }
</style>
