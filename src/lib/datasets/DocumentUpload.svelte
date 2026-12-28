<script lang="ts">
  import { onDestroy, tick, untrack } from 'svelte';
  import { SvelteSet } from 'svelte/reactivity';
  import { beforeNavigate } from '$app/navigation';
  import { Button, Icon, Pill } from '$goldfin/lib/index.js';
  import { uploadDocument } from './api.ts';
  import { addDocument, datasetStore, refreshDataset, trackUpload } from './store.svelte.js';
  import { createUploadQueue, mayHaveSaved, type Upload } from './upload.ts';

  const LEAVE =
    'Documents are still uploading. If you leave, those still waiting will not be uploaded, and those already uploading may still be saved. Leave anyway?';
  const STATES: Record<Upload['state'], { label: string; variant: string }> = {
    waiting: { label: 'Waiting', variant: '' },
    uploading: { label: 'Uploading', variant: 'running-pill' },
    saved: { label: 'Saved', variant: 'ok-pill' },
    refused: { label: 'Refused', variant: 'missing' },
    failed: { label: 'Failed', variant: 'missing' }
  };

  let { datasetId, uploading = $bindable(false) }: { datasetId: string; uploading?: boolean } =
    $props();
  // The page keys this component on the id. Held, so a late reply cannot follow the operator elsewhere.
  const target = untrack(() => datasetId);

  let uploads = $state.raw<readonly Upload[]>([]);
  let over = $state(false);
  // A retried row stays where the operator found it, instead of jumping back down the list.
  const retried = new SvelteSet<number>();

  const isUnfinished = (upload: Upload) =>
    upload.state === 'waiting' || upload.state === 'uploading';
  const queue = createUploadQueue(
    (file) => trackUpload(target, send(file)),
    (next) => {
      uploads = next;
      uploading = next.some(isUnfinished);
    }
  );

  async function send(file: File): Promise<void> {
    try {
      addDocument(target, await uploadDocument(target, file));
    } catch (error) {
      // So the operator has a current list to check before retrying.
      if (mayHaveSaved(error)) void refreshDataset(target);
      throw error;
    }
  }

  // Drops wait for the Dataset to load, so none goes to one that is gone.
  const ready = $derived(datasetStore.open?.id === target && datasetStore.open.state === 'loaded');
  const finished = $derived(uploads.filter((u) => !isUnfinished(u)).length);
  const unfinished = $derived(finished < uploads.length);

  const listedFirst = (upload: Upload) => 'reason' in upload || retried.has(upload.key);
  const ordered = $derived(
    uploads.toSorted((a, b) => Number(listedFirst(b)) - Number(listedFirst(a)))
  );

  // The only live region. It does not change as files move, so a screen reader hears start and outcome.
  const summary = $derived.by(() => {
    if (unfinished) return 'Uploading Documents…';
    const counts = (['saved', 'refused', 'failed'] as const)
      .map((state) => ({ state, count: uploads.filter((u) => u.state === state).length }))
      .filter(({ count }) => count)
      .map(({ state, count }) => `${count} ${state}`);
    return counts.length ? `${counts.join(', ')}.` : '';
  });

  function choose(event: Event & { currentTarget: HTMLInputElement }): void {
    const input = event.currentTarget;
    queue.add(input.files ?? []);
    // So that choosing the same file again is still a change.
    input.value = '';
  }

  const holdsFiles = (event: DragEvent) => event.dataTransfer?.types.includes('Files') ?? false;

  function dragOverZone(event: DragEvent): void {
    if (!holdsFiles(event)) return;
    event.preventDefault();
    over = true;
  }

  function drop(event: DragEvent): void {
    if (!holdsFiles(event)) return;
    event.preventDefault();
    over = false;
    queue.add(event.dataTransfer?.files ?? []);
  }

  // Outside the drop zone, the browser would open the file in place of the app and lose the uploads.
  function guardDrop(event: DragEvent): void {
    if (event.defaultPrevented || !event.dataTransfer || !holdsFiles(event)) return;
    event.preventDefault();
    event.dataTransfer.dropEffect = 'none';
  }

  async function retry(
    event: MouseEvent & { currentTarget: HTMLButtonElement },
    key: number
  ): Promise<void> {
    // The second click of a double click may land on the row that moved under the pointer.
    if (event.detail > 1) return;
    const row = event.currentTarget.closest('li');
    retried.add(key);
    queue.retry(key);
    await tick();
    // The button is gone, so keyboard focus goes to its row.
    row?.focus();
  }

  beforeNavigate((navigation) => {
    if (!unfinished) return;
    // Cancelling an unload makes the browser ask in its own words.
    if (navigation.type === 'leave' || !window.confirm(LEAVE)) navigation.cancel();
  });

  onDestroy(() => {
    queue.stop();
    // A stopped queue reports nothing more.
    uploading = false;
  });
</script>

<svelte:window ondragover={guardDrop} ondrop={guardDrop} />

{#if ready || uploads.length}
  <div class="uploads">
    {#if ready}
      <!-- Not FileDrop: it takes one file and filters by type, and the server decides the types. -->
      <label
        class={['drop gf-drop', { over }]}
        ondragover={dragOverZone}
        ondragleave={() => (over = false)}
        ondrop={drop}
      >
        <Icon name="file" size={20} />
        <span class="doc">
          <span class="name">Upload Documents</span>
          <span class="sub">Choose Documents or drop them here</span>
        </span>
        <input type="file" multiple onchange={choose} />
      </label>
    {/if}

    <div class="od-cluster">
      <p class={['summary', { 'sr-only': !summary }]} role="status">{summary}</p>
      {#if unfinished}
        <p class="progress">
          {finished} of {uploads.length} finished. Stay here until they are done.
        </p>
      {/if}
    </div>

    {#if uploads.length}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex (a scrolling list needs keyboard scrolling) -->
      <ul class="od-scroll" aria-label="Uploads" tabindex="0">
        {#each ordered as upload (upload.key)}
          <li tabindex="-1">
            <span class="file-name">{upload.file.name}</span>
            <Pill variant={STATES[upload.state].variant}>{STATES[upload.state].label}</Pill>
            {#if 'reason' in upload}
              <p class="reason">{upload.reason}</p>
              <Button
                aria-label={`Retry ${upload.file.name}`}
                onclick={(event: MouseEvent & { currentTarget: HTMLButtonElement }) =>
                  void retry(event, upload.key)}
              >
                Retry
              </Button>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </div>
{/if}

<style>
  .uploads {
    display: grid;
    gap: 8px;
  }

  .summary,
  .progress,
  .reason {
    margin: 0;
    color: var(--ufg2);
  }

  ul {
    max-block-size: 320px;
    margin: 0;
    padding: 0;
    list-style: none;
    border: 1px solid var(--uline);
    border-radius: var(--radius-control);
  }

  li {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    justify-items: start;
    gap: 4px 12px;
    padding: 6px 12px;
  }

  li + li {
    border-block-start: 1px solid var(--uline);
  }

  li > :global(:nth-child(even)) {
    justify-self: end;
  }

  /* The list clips what reaches past its edge, so the ring sits inside the row. */
  li:focus-visible {
    outline-offset: -2px;
  }

  /* The name as chosen, repeated spaces included. */
  .file-name {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .reason {
    overflow-wrap: anywhere;
  }
</style>
