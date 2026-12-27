<script lang="ts">
  import { onDestroy, onMount, tick } from 'svelte';
  import { Button, ConfirmDialog, Section, Table } from '$goldfin/lib/index.js';
  import { datasetStore, openDataset, removeDocument } from './store.svelte.js';

  let { datasetId }: { datasetId: string } = $props();

  const columns = [
    { key: 'name', label: 'Name' },
    { key: 'type', label: 'Type', width: '14%' },
    { key: 'size', label: 'Size', width: '14%' },
    { key: 'uploadedAt', label: 'Uploaded', width: '26%' }
  ];
  const TYPE_LABELS: Partial<Record<string, string>> = {
    'application/pdf': 'PDF',
    'image/jpeg': 'JPEG',
    'image/png': 'PNG',
    'application/vnd.openxmlformats-officedocument.wordprocessingml.document': 'DOCX',
    'text/plain': 'Plain text'
  };

  // Decimal units, so the server's 30,000,000-byte limit reads as 30.0 MB.
  function formatSize(bytes: number): string {
    if (bytes < 1000) return `${bytes} B`;
    // From 999,950 bytes, one decimal of KB would read "1000.0 KB".
    if (bytes < 999_950) return `${(bytes / 1000).toFixed(1)} KB`;
    return `${(bytes / 1_000_000).toFixed(1)} MB`;
  }

  // The store may still hold the previously selected Dataset on the first render.
  const open = $derived(datasetStore.open?.id === datasetId ? datasetStore.open : null);
  const datasetName = $derived(open?.state === 'loaded' ? open.dataset.name : '');
  // Size and upload time stay numbers, so the table sorts them by value.
  const rows = $derived(
    open?.state === 'loaded'
      ? open.dataset.documents.map((document) => ({
          id: document.id,
          name: document.name,
          type: TYPE_LABELS[document.mediaType] ?? document.mediaType,
          size: document.size,
          uploadedAt: Date.parse(document.uploadedAt)
        }))
      : []
  );

  let emptyNote = $state<HTMLElement | null>(null);
  let left = false;
  onDestroy(() => {
    left = true;
  });
  const listed = () => [...document.querySelectorAll<HTMLElement>('[data-document]')];

  async function remove(documentId: string): Promise<void> {
    const index = listed().findIndex((cell) => cell.dataset.document === documentId);
    await removeDocument(datasetId, documentId);
    await tick();
    // The operator may have left while it was deleting.
    if (left) return;
    // The button pressed is gone with its row, so focus goes to the one that took its place.
    const cells = listed();
    const next = cells[Math.min(index, cells.length - 1)]?.querySelector('button');
    (next ?? emptyNote)?.focus();
  }

  onMount(() => {
    void openDataset(datasetId);
  });
</script>

{#if !open || open.state === 'loading'}
  <Section title="Documents" id="documents-loading">
    <p class="note" role="status">Loading Documents…</p>
  </Section>
{:else if open.state === 'loaded'}
  <Section title={datasetName} id="documents" class="documents">
    {#if !rows.length}
      <p class="note" tabindex="-1" bind:this={emptyNote}>This Dataset has no Documents yet.</p>
    {:else}
      <Table {columns} {rows} label="" caption={`Documents in ${datasetName}`} variant="contained">
        {#snippet cell(row: Record<string, unknown>, column: { key: string })}
          {#if column.key === 'name'}
            <!-- Names may repeat, so each row also shows the start of its Document id. -->
            {@const shortId = String(row.id).slice(0, 8)}
            {@const name = String(row.name)}
            <div class="document-cell" data-document={row.id}>
              <div>
                <span class="document-name">{name}</span>
                <span class="document-id">ID {shortId}</span>
              </div>
              <ConfirmDialog
                iconTrigger
                tone="bad"
                icon="trash"
                trigger={`Remove ${name}, ID ${shortId}`}
                title="Remove this Document?"
                description={`This erases “${name}” (ID ${shortId}) from “${datasetName}”. Past Runs and saved Probes keep its name and extracted text until they are deleted or replaced.`}
                action="Remove"
                onConfirm={() => remove(String(row.id))}
              />
            </div>
          {:else if column.key === 'size'}
            {formatSize(Number(row.size))}
          {:else if column.key === 'uploadedAt'}
            <!-- Seconds, so Documents uploaded in one minute still differ. -->
            {new Date(Number(row.uploadedAt)).toLocaleString(undefined, {
              dateStyle: 'medium',
              timeStyle: 'medium'
            })}
          {:else}
            {row[column.key]}
          {/if}
        {/snippet}
      </Table>
    {/if}
  </Section>
{:else}
  <Section title="Dataset unavailable" id="documents-failed">
    <p class="note" role="alert">{open.message}</p>
    {#if open.retryable}
      <Button onclick={() => void openDataset(datasetId)}>Retry</Button>
    {/if}
  </Section>
{/if}

<style>
  :global(.documents .section-title) {
    overflow-wrap: anywhere;
  }

  .document-cell {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }

  .document-cell > div {
    min-inline-size: 0;
  }

  /* A long name would otherwise squeeze the button. */
  .document-cell > :global(button) {
    flex: none;
  }

  .document-name,
  .document-id {
    display: block;
  }

  /* The name as uploaded, repeated spaces included. */
  .document-name {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .document-id {
    color: var(--ufg3);
    font: 500 11px var(--font-mono);
  }
</style>
