<script lang="ts">
  import { onMount } from 'svelte';
  import { Button, Select } from '$goldfin/lib/index.js';
  import { getDataset, type DatasetDetail } from '../datasets/api.ts';
  import { messageFor } from '../request-core.ts';
  import { chooseDocument, workflowStore } from './store.svelte.js';

  // The parent keys this component on `datasetId`, so one instance reads one Dataset.
  let { label, datasetId }: { label: string; datasetId: string | undefined } = $props();

  let dataset = $state<DatasetDetail | null>(null);
  let failure = $state('');

  // shortcut: a Document deleted elsewhere stays listed until reload; refetch on a 410 if that happens often.
  async function load(id: string): Promise<void> {
    failure = '';
    try {
      dataset = await getDataset(id);
    } catch (error) {
      failure = messageFor(error, 'Could not load the Documents. Try again.');
    }
  }

  // Names may repeat, so each one also shows the start of its Document id.
  const items = $derived(
    (dataset?.documents ?? []).map(({ id, name }) => ({
      value: id,
      label: `${name} · ID ${id.slice(0, 8)}`
    }))
  );
  const chosenId = $derived.by(() => {
    const chosen = workflowStore.probeDocument;
    return chosen && !(chosen instanceof File) ? chosen.id : '';
  });

  function choose(id: string): void {
    chooseDocument(dataset?.documents.find((document) => document.id === id) ?? null);
  }

  onMount(() => {
    if (datasetId) void load(datasetId);
  });
</script>

{#if !datasetId}
  <p class="note">Choose a Dataset on the Dataset node in Node Graphs, then save.</p>
{:else if failure}
  <p class="note error" role="alert">{failure}</p>
  <!-- Its own box, so the column does not stretch the button. -->
  <div><Button onclick={() => void load(datasetId)}>Retry</Button></div>
{:else if !dataset}
  <p class="note" role="status">Loading Documents…</p>
{:else if !items.length}
  <p class="note">
    {dataset.name} has no Documents yet. Add one in
    <a href="/evaluations/test-data/?dataset={encodeURIComponent(datasetId)}">Test Data</a>.
  </p>
{:else}
  <div class="picker">
    <Select
      {label}
      placeholder="Choose a Document"
      {items}
      disabled={workflowStore.probeBusy}
      bind:value={() => chosenId, choose}
    />
  </div>
{/if}

<style>
  /* A long name grows the control instead of spilling out of its fixed height. */
  .picker :global(.dd-trigger) {
    block-size: auto;
    padding-block: 9px;
  }
  /* Underlined, so it reads as a link without relying on colour. */
  a {
    color: inherit;
    text-decoration: underline;
  }
</style>
