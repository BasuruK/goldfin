<script lang="ts">
  import { onMount } from 'svelte';
  import { messageFor } from '#lib/request-core.ts';
  import { Button, Dialog, Input } from '$goldfin/lib/index.js';
  import DatasetList from '#lib/datasets/DatasetList.svelte';
  import { addDataset, datasetStore, loadDatasetList } from '#lib/datasets/store.svelte.js';

  let createOpen = $state(false);
  let draft = $state({ name: '', saving: false, error: '' });

  function resetDraft(open: boolean): void {
    if (open) draft = { name: '', saving: false, error: '' };
  }

  async function create(): Promise<void> {
    const submitted = draft;
    if (submitted.saving) return;
    submitted.saving = true;
    submitted.error = '';
    try {
      await addDataset(submitted.name);
      // A dialog closed and reopened while saving holds a newer draft.
      if (draft === submitted) createOpen = false;
    } catch (error) {
      submitted.error = messageFor(error, 'Could not save the Dataset. Try again.');
      submitted.saving = false;
    }
  }

  onMount(() => {
    void loadDatasetList();
  });
</script>

<svelte:head><title>Test Data · Goldfin</title></svelte:head>

<div class="test-data-page">
  <header>
    <div>
      <h1 class="page-title">Test Data</h1>
      <p class="page-lead">Keep the Documents you test with in named Datasets.</p>
    </div>
    <!-- A create while the list loads could be overwritten by the list reply. -->
    {#if datasetStore.listState === 'loaded'}
      <Dialog
        bind:open={createOpen}
        onOpenChange={resetDraft}
        trigger="New Dataset"
        title="New Dataset"
        description="Name the Dataset in 1 to 80 characters."
      >
        <form
          onsubmit={(event) => {
            event.preventDefault();
            void create();
          }}
        >
          <!-- No maxlength: it counts UTF-16 units, and the server counts runes. -->
          <!-- The dialog would start on its close button. A frame late, so it first remembers the trigger. -->
          <Input
            label="Dataset name"
            required
            bind:value={draft.name}
            readonly={draft.saving}
            {@attach (input: HTMLInputElement) => {
              requestAnimationFrame(() => input.focus());
            }}
          />
        </form>
        {#if draft.error}<p class="note error" role="alert">{draft.error}</p>{/if}
        {#snippet actions()}
          <Button class="primary" disabled={draft.saving} onclick={() => void create()}>
            {draft.saving ? 'Creating…' : 'Create'}
          </Button>
        {/snippet}
      </Dialog>
    {/if}
  </header>

  <DatasetList />
</div>

<style>
  .test-data-page {
    display: grid;
    gap: 16px;
    padding-block-start: clamp(12px, 3vw, 40px);
  }

  header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    margin-block-end: 4px;
  }
</style>
