<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import { Button, Icon, Section, Select } from '$goldfin/lib/index.js';
  import { connectorKind } from '#lib/connector-kind.ts';
  import ConnectorCard from '#lib/connectors/ConnectorCard.svelte';
  import ConnectorDialog from '#lib/connectors/ConnectorDialog.svelte';
  import ConnectorToast from '#lib/connectors/ConnectorToast.svelte';
  import { providerByType } from '#lib/connectors/api.ts';
  import {
    connectorStore,
    disposeConnectorsPage,
    loadConnectorList,
    openAddDialog
  } from '#lib/connectors/store.svelte.js';

  const sortOptions = [
    { value: 'default', label: 'Default order' },
    { value: 'ascending', label: 'Name A–Z' },
    { value: 'descending', label: 'Name Z–A' }
  ];
  const kindOptions = [
    { value: 'all', label: 'All kinds' },
    { value: 'ocr', label: 'OCR' },
    { value: 'llm', label: 'LLM' },
    { value: 'fused', label: 'Web Request' }
  ];

  let query = $state('');
  let sort = $state('default');
  let kindFilter = $state('all');
  let searchInput: HTMLInputElement;

  const listLoaded = $derived(connectorStore.listState === 'loaded');
  const total = $derived(connectorStore.connectors.length);

  const visibleConnectors = $derived.by(() => {
    const search = query.trim().toLowerCase();
    const matches = connectorStore.connectors.filter((connector) => {
      const kind = connectorKind(connector);
      if (kindFilter !== 'all' && kind !== kindFilter) return false;
      const provider = providerByType(connector.providerType).label;
      return [connector.name, provider, kind ?? ''].some((value) =>
        value.toLowerCase().includes(search)
      );
    });

    if (sort === 'default') return matches;
    const direction = sort === 'descending' ? -1 : 1;
    return matches.toSorted((a, b) => {
      const aName = a.name || providerByType(a.providerType).label;
      const bName = b.name || providerByType(b.providerType).label;
      return direction * aName.localeCompare(bName, undefined, { sensitivity: 'base' });
    });
  });

  function clearFilters(): void {
    query = '';
    kindFilter = 'all';
    searchInput.focus();
  }

  onMount(() => {
    void loadConnectorList();
  });

  onDestroy(() => {
    disposeConnectorsPage();
  });
</script>

<svelte:head>
  <title>Connectors · Goldfin</title>
</svelte:head>

<div class="connectors-page">
  <header class="connectors-head">
    <div>
      <h1 class="page-title">Connectors</h1>
      <p class="page-lead">Registered OCR, LLM, and Web Request endpoints.</p>
    </div>
    <Button type="button" class="primary" onclick={openAddDialog}>
      <Icon name="plug" size={16} />
      Add connector
    </Button>
  </header>

  <div class="connectors-toolbar" role="search" aria-label="Connector list">
    <div class="connectors-search">
      <span class="search-icon" aria-hidden="true"></span>
      <input
        class="input"
        type="search"
        aria-label="Search Connectors"
        placeholder="Find Connectors by name or type…"
        disabled={!listLoaded}
        bind:this={searchInput}
        bind:value={query}
      />
    </div>
    <div class="connectors-options">
      <Select label="Sort by" items={sortOptions} bind:value={sort} disabled={!listLoaded} />
      <Select
        label="Filter by kind"
        items={kindOptions}
        bind:value={kindFilter}
        disabled={!listLoaded}
      />
    </div>
  </div>

  {#if listLoaded}
    <p class="connectors-count" role="status">
      {#if visibleConnectors.length === total}
        {total} {total === 1 ? 'Connector' : 'Connectors'}
      {:else}
        Showing {visibleConnectors.length} of {total} Connectors
      {/if}
    </p>
  {/if}

  {#if connectorStore.deleteError}
    <p class="note error" role="alert">{connectorStore.deleteError}</p>
  {/if}

  {#if connectorStore.listState === 'loading' || connectorStore.listState === 'idle'}
    <Section title="Connectors" id="connectors-loading">
      <p class="note" role="status">Loading Connectors…</p>
    </Section>
  {:else if connectorStore.listState === 'failed'}
    <Section title="Connectors unavailable" id="connectors-failed">
      <p class="note" role="alert">{connectorStore.listError}</p>
      <Button type="button" onclick={() => loadConnectorList()}>Retry</Button>
    </Section>
  {:else if total === 0}
    <div class="connectors-empty">
      <Icon name="plug" size={28} />
      <h2>No connectors yet</h2>
      <p>Add a Web Request, Azure OCR, or LLM Connector to get started.</p>
    </div>
  {:else if visibleConnectors.length === 0}
    <div class="connectors-empty">
      <h2>No matching Connectors</h2>
      <p>Try a different search or kind.</p>
      <Button type="button" onclick={clearFilters}>Clear filters</Button>
    </div>
  {:else}
    <div class="connector-grid" role="list">
      {#each visibleConnectors as connector (connector.id)}
        <div role="listitem">
          <ConnectorCard {connector} />
        </div>
      {/each}
    </div>
  {/if}
</div>

<ConnectorDialog />
<ConnectorToast />

<style>
  .connectors-page {
    display: grid;
    gap: 16px;
    container-type: inline-size;
    padding-block-start: clamp(12px, 3vw, 40px);
  }

  .connectors-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    margin-block-end: 4px;
  }

  .connectors-toolbar {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 8px;
  }

  .connectors-search {
    position: relative;
  }

  .connectors-search input {
    padding-inline-start: 32px;
    font-family: var(--font-ui);
  }

  .search-icon {
    position: absolute;
    inset-block-start: 12px;
    inset-inline-start: 11px;
    inline-size: 10px;
    block-size: 10px;
    border: 1.5px solid var(--ufg3);
    border-radius: 50%;
    pointer-events: none;
  }

  .search-icon::after {
    content: '';
    position: absolute;
    inset-block-start: 7px;
    inset-inline-start: 6px;
    inline-size: 5px;
    block-size: 1.5px;
    border-radius: 1px;
    background: var(--ufg3);
    rotate: 45deg;
  }

  .connectors-options {
    display: grid;
    grid-template-columns: repeat(2, minmax(8rem, 1fr));
    gap: 8px;
  }

  .connectors-options :global(.label) {
    position: absolute;
    inline-size: 1px;
    block-size: 1px;
    clip-path: inset(50%);
  }

  .connectors-count {
    margin: 0;
    color: var(--ufg3);
    font-size: 13px;
  }

  .connectors-empty {
    display: grid;
    align-content: center;
    justify-items: center;
    gap: 8px;
    min-block-size: 180px;
    margin-block-start: 12px;
    padding: 24px;
    border-radius: var(--radius-panel);
    background: var(--usurf);
    text-align: center;
  }

  .connectors-empty h2 {
    margin: 0;
    color: var(--ufg);
    font: 600 15px/1.4 var(--font-ui);
  }

  .connectors-empty p {
    margin: 0;
    color: var(--ufg2);
  }

  @container (max-width: 520px) {
    .connectors-toolbar {
      grid-template-columns: minmax(0, 1fr);
    }

    .connectors-options {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
</style>
