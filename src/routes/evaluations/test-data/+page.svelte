<script lang="ts">
  import { onMount } from 'svelte';
  import { browser } from '$app/env';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { messageFor } from '#lib/request-core.ts';
  import { Dialog, Input, LoadingButton } from '$goldfin/lib/index.js';
  import DatasetActions from '#lib/datasets/DatasetActions.svelte';
  import DatasetList from '#lib/datasets/DatasetList.svelte';
  import DocumentList from '#lib/datasets/DocumentList.svelte';
  import DocumentUpload from '#lib/datasets/DocumentUpload.svelte';
  import {
    addDataset,
    datasetStore,
    loadDatasetList,
    TEST_DATA_PATH
  } from '#lib/datasets/store.svelte.js';

  // The page is prerendered, and only the browser has the query string.
  const selectedId = $derived(browser ? page.url.searchParams.get('dataset') : null);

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

  let heading = $state<HTMLHeadingElement | null>(null);
  let uploading = $state(false);

  async function leaveDeleted(id: string): Promise<void> {
    // The delete may answer after the operator has moved on.
    if (page.url.searchParams.get('dataset') !== id) return;
    await goto(TEST_DATA_PATH, { replace: true });
    heading?.focus();
  }

  onMount(() => {
    void loadDatasetList();
  });
</script>

<svelte:head><title>Test Data · Goldfin</title></svelte:head>

<div class="test-data-page">
  <header>
    <div>
      <h1 class="page-title" tabindex="-1" bind:this={heading}>Test Data</h1>
      <p class="page-lead">Keep the Documents you test with in named Datasets.</p>
    </div>
    <!-- A create while the list loads could be overwritten by the list reply. -->
    {#if !selectedId && datasetStore.listState === 'loaded'}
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
          <LoadingButton
            variant="primary"
            busy={draft.saving}
            idle="Create"
            working="Creating…"
            onclick={() => void create()}
          />
        {/snippet}
      </Dialog>
    {/if}
  </header>

  {#if selectedId}
    <a class="all-datasets" href={TEST_DATA_PATH}>← All Datasets</a>
    <!-- Keyed, so choosing another Dataset loads it. -->
    {#key selectedId}
      <DatasetActions datasetId={selectedId} {uploading} ondeleted={leaveDeleted} />
      <DocumentUpload datasetId={selectedId} bind:uploading />
      <DocumentList datasetId={selectedId} />
    {/key}
  {:else}
    <DatasetList />
  {/if}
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

  .all-datasets {
    justify-self: start;
    color: var(--ufg2);
    text-decoration: none;
  }

  .all-datasets:active {
    color: var(--ufg);
  }

  @media (hover: hover) and (pointer: fine) {
    .all-datasets:hover {
      color: var(--ufg);
      text-decoration: underline;
    }
  }
</style>
