<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { Button, LoadingStatus, Select } from '$goldfin/lib/index.js';
  import { datasetHref, getDataset, type DatasetDetail } from '../datasets/api.ts';
  import { messageFor } from '../request-core.ts';
  import { chooseDocument, workflowStore } from './store.svelte.js';

  // The parent keys this component on `datasetId`, so one instance reads one Dataset.
  let { label, datasetId }: { label: string; datasetId: string | undefined } = $props();

  let dataset = $state<DatasetDetail | null>(null);
  let failure = $state('');
  let root: HTMLDivElement;

  // shortcut: a Document deleted elsewhere stays listed until reload; refetch on a 410 if that happens often.
  async function load(id: string): Promise<void> {
    failure = '';
    try {
      dataset = await getDataset(id);
    } catch (error) {
      failure = messageFor(error, 'Could not load the Documents. Try again.');
    }
  }

  // Retry unmounts its own button, so focus moves to what replaced it.
  async function retry(id: string): Promise<void> {
    await load(id);
    await tick();
    root.querySelector<HTMLElement>('button, a')?.focus();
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

<!-- display: contents keeps the column layout; the box only scopes the focus move. -->
<div bind:this={root} style="display: contents">
  {#if !datasetId}
    <p class="note">Choose a Dataset on the Dataset node in Node Graphs, then save.</p>
  {:else if failure}
    <p class="note error" role="alert">{failure}</p>
    <!-- Its own box, so the column does not stretch the button. -->
    <div><Button onclick={() => void retry(datasetId)}>Retry</Button></div>
  {:else if !dataset}
    <LoadingStatus text="Loading Documents…" />
  {:else if !items.length}
    <p class="note">
      {dataset.name} has no Documents yet. Add one in
      <a href={datasetHref(datasetId)}>Test Data</a>.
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
</div>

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
