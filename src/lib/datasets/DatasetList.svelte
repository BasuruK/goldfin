<script lang="ts">
  import { Button, Section, Table } from '$goldfin/lib/index.js';
  import { datasetHref, datasetStore, loadDatasetList } from './store.svelte.js';

  const columns = [
    { key: 'name', label: 'Name' },
    { key: 'documentCount', label: 'Documents' }
  ];
  // Table rows are plain records, which an interface is not assignable to.
  const rows = $derived(datasetStore.datasets.map((dataset) => ({ ...dataset })));
</script>

{#if datasetStore.listState === 'loading'}
  <Section title="Datasets" id="datasets-loading">
    <p class="note" role="status">Loading Datasets…</p>
  </Section>
{:else if datasetStore.listState === 'failed'}
  <Section title="Datasets unavailable" id="datasets-failed">
    <p class="note" role="alert">{datasetStore.listError}</p>
    <Button onclick={() => void loadDatasetList()}>Retry</Button>
  </Section>
{:else if !datasetStore.datasets.length}
  <Section title="No Datasets yet" id="datasets-empty">
    <p class="note">
      A Dataset is a named collection of Documents that a Run executes over. Choose New Dataset to
      create your first one.
    </p>
  </Section>
{:else}
  <Table {columns} {rows} label="" caption="Datasets" variant="contained">
    {#snippet cell(row: Record<string, unknown>, column: { key: string })}
      {#if column.key === 'name'}
        <a href={datasetHref(String(row.id))}>
          {row.name}
        </a>
      {:else}
        {row[column.key]}
      {/if}
    {/snippet}
  </Table>
{/if}

<style>
  /* Underlined, so it reads as a link without relying on colour. */
  a {
    color: inherit;
  }

  a:active {
    color: var(--ufg2);
  }
</style>
