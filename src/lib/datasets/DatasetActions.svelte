<script lang="ts">
  import { Button, ConfirmDialog, Dialog, Input, LoadingButton } from '$goldfin/lib/index.js';
  import { messageFor } from '../request-core.ts';
  import { changeDatasetName, datasetStore, removeDataset } from './store.svelte.js';

  interface Props {
    datasetId: string;
    /** Deleting would strand uploads still on their way, so Delete waits for them. */
    uploading: boolean;
    ondeleted: (id: string) => Promise<void>;
  }
  let { datasetId, uploading, ondeleted }: Props = $props();

  const dataset = $derived(
    datasetStore.open?.id === datasetId && datasetStore.open.state === 'loaded'
      ? datasetStore.open.dataset
      : null
  );
  const erases = $derived.by(() => {
    const count = dataset?.documents.length ?? 0;
    if (!count) return `“${dataset?.name}” has no Documents, so none will be erased.`;
    return `This erases ${count} ${count === 1 ? 'Document' : 'Documents'} in “${dataset?.name}”.`;
  });

  // An upload sent before the operator left and came back is not in the page's own queue.
  const waits = $derived(uploading || !!datasetStore.sending[datasetId]);

  let renameOpen = $state(false);
  let draft = $state({ name: '', saving: false, error: '' });

  function resetDraft(open: boolean): void {
    if (open) draft = { name: dataset?.name ?? '', saving: false, error: '' };
  }

  async function rename(): Promise<void> {
    const submitted = draft;
    if (submitted.saving) return;
    submitted.saving = true;
    submitted.error = '';
    try {
      await changeDatasetName(datasetId, submitted.name);
      // A dialog closed and reopened while saving holds a newer draft.
      if (draft === submitted) renameOpen = false;
    } catch (error) {
      submitted.error = messageFor(error, 'Could not rename the Dataset. Try again.');
      submitted.saving = false;
    }
  }

  async function remove(): Promise<void> {
    // The page keys this component on the id, but the reply may come after it is gone.
    const id = datasetId;
    await removeDataset(id);
    await ondeleted(id);
  }
</script>

{#if dataset}
  <div class="dataset-head">
    <h2>{dataset.name}</h2>
    <div class="od-cluster">
      <Dialog
        bind:open={renameOpen}
        onOpenChange={resetDraft}
        trigger="Rename"
        title="Rename Dataset"
        description="Name the Dataset in 1 to 80 characters."
      >
        <form
          onsubmit={(event) => {
            event.preventDefault();
            void rename();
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
            idle="Save"
            working="Saving…"
            onclick={() => void rename()}
          />
        {/snippet}
      </Dialog>
      {#if waits}
        <!-- ConfirmDialog cannot disable its trigger, so a disabled button stands in for it. -->
        <Button class="danger" disabled aria-describedby="delete-waits">Delete</Button>
      {:else}
        <ConfirmDialog
          tone="bad"
          icon="trash"
          trigger="Delete"
          title="Delete this Dataset?"
          description={`${erases} Past Runs and saved Probes keep each Document’s name and extracted text until they are deleted or replaced.`}
          action="Delete"
          onConfirm={remove}
        />
      {/if}
    </div>
    {#if waits}
      <p class="waits" id="delete-waits">Delete is available once the uploads finish.</p>
    {/if}
  </div>
{/if}

<style>
  .dataset-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px 12px;
  }

  /* The name as saved, repeated spaces included. */
  h2 {
    min-inline-size: 0;
    margin: 0;
    font-size: 18px;
    line-height: 1.3;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .waits {
    flex-basis: 100%;
    margin: 0;
    color: var(--ufg2);
    text-align: end;
  }
</style>
