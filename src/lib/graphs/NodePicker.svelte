<script lang="ts">
  import { Popover } from 'bits-ui';
  import { Input, Pill } from '$goldfin/lib/index.js';
  import { isDocumentSource } from '../graph-connection.ts';
  import { operationLabel } from '../graph-model.ts';
  import {
    addGraphNodeFromConnector,
    connectorSelectItems,
    graphEditorStore
  } from './editor-store.svelte.js';

  let open = $state(false);
  let query = $state('');
  const source = $derived(graphEditorStore.draft?.nodes.find(isDocumentSource));
  const items = $derived([
    { value: 'file', label: 'File', type: 'Built-in' },
    { value: 'dataset', label: 'Dataset', type: 'Built-in' },
    ...connectorSelectItems(),
    { value: 'toon-json', label: 'TOON → JSON', type: 'Built-in' },
    { value: 'display', label: 'Display', type: 'Built-in' }
  ]);
  const matches = $derived(
    items.filter(({ label, type }) =>
      (label + ' ' + type).toLowerCase().includes(query.trim().toLowerCase())
    )
  );

  /** File and Dataset are the two Document sources, and a graph takes only one. */
  function taken(value: string): string {
    if (!source || (value !== 'file' && value !== 'dataset')) return '';
    return value === source.operation ? ' · Added' : ` · ${operationLabel(source)} added`;
  }
</script>

<Popover.Root
  bind:open
  onOpenChange={() => {
    query = '';
  }}
>
  <Popover.Trigger
    class="btn primary add-node"
    aria-label="Add node"
    title="Add node"
    disabled={graphEditorStore.saving}
  >
    <span aria-hidden="true">+</span>
  </Popover.Trigger>
  <Popover.Portal>
    <Popover.Content
      class="dd-menu node-picker"
      side="top"
      align="end"
      sideOffset={8}
      collisionPadding={12}
      role="dialog"
      aria-label="Add node"
    >
      <Input label="Search nodes" placeholder="Name or type" bind:value={query} />
      <div class="results">
        {#each matches as item (item.value)}
          <button
            class="dd-opt"
            type="button"
            disabled={graphEditorStore.saving || Boolean(taken(item.value))}
            onclick={() => {
              open = false;
              addGraphNodeFromConnector(item.value);
            }}
          >
            <span>{item.label}</span>
            <Pill>{item.type}{taken(item.value)}</Pill>
          </button>
        {:else}
          <p class="note" role="status">No matching nodes.</p>
        {/each}
      </div>
    </Popover.Content>
  </Popover.Portal>
</Popover.Root>

<style>
  :global(.btn.add-node) {
    position: absolute;
    inset-inline-end: 16px;
    inset-block-end: 16px;
    z-index: 2;
    inline-size: 44px;
    block-size: 44px;
    border-radius: 50%;
    justify-content: center;
    padding: 0;
    font: 400 26px/1 var(--font-ui);
    box-shadow: var(--umenushadow);
  }
  :global(.dd-menu.node-picker) {
    inline-size: min(320px, 100vi - 24px);
    max-block-size: min(400px, var(--bits-popover-content-available-height, 70dvh));
    padding: 12px;
    gap: 8px;
  }
  .results {
    overflow-y: auto;
    overscroll-behavior: contain;
  }
  .dd-opt {
    inline-size: 100%;
    grid-template-columns: minmax(0, 1fr) auto;
    min-block-size: 44px;
    overflow-wrap: anywhere;
  }
  .dd-opt:focus-visible {
    outline-offset: -2px;
  }
  .dd-opt:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
</style>
