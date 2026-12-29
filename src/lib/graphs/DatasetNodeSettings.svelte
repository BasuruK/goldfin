<script lang="ts">
  import { Button, Select, Switch } from '$goldfin/lib/index.js';
  import type { WorkflowNodeDraft } from '../workflows/api.ts';
  import {
    graphEditorStore as store,
    isDatasetUnlisted,
    loadGraphDatasets,
    patchGraphNode
  } from './editor-store.svelte.js';

  let { node }: { node: WorkflowNodeDraft } = $props();
  const items = $derived(store.datasets.map(({ id, name }) => ({ value: id, label: name })));
</script>

{#if store.datasetsState === 'failed'}
  <p class="note error" role="alert">{store.datasetsError}</p>
  <!-- Its own box, so the fields grid does not stretch the button to look like an input. -->
  <div><Button onclick={() => void loadGraphDatasets()}>Retry</Button></div>
{:else if store.datasetsState !== 'loaded'}
  <p role="status">Loading Datasets…</p>
{:else}
  {#if isDatasetUnlisted(node)}
    <p class="note error" role="alert">
      The chosen Dataset was not found. Choose another to save changes.
    </p>
  {/if}
  {#if items.length}
    <Select
      label="Dataset"
      placeholder="Choose a Dataset"
      {items}
      bind:value={
        () => node.datasetId ?? '', (datasetId: string) => patchGraphNode(node.id, { datasetId })
      }
    />
  {:else}
    <p>No Datasets yet. Add one in <a href="/evaluations/test-data/">Test Data</a>.</p>
  {/if}
{/if}
<Switch
  label="Retry on rate limits"
  description="When off, a rate-limited Document fails and the rest continue."
  bind:checked={
    () => !node.failOnRateLimit,
    (retry: boolean) => patchGraphNode(node.id, { failOnRateLimit: !retry })
  }
/>
<p>Connect this Dataset to one or more OCR or LLM nodes.</p>

<style>
  p {
    font: 400 12px/1.5 var(--font-ui);
    color: var(--ufg3);
    margin: 0;
  }
  /* Underlined, so it reads as a link without relying on colour. */
  a {
    color: inherit;
  }
</style>
