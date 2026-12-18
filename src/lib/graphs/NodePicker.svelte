<script lang="ts">
  import { Popover } from 'bits-ui';
  import { Input, Pill } from '$goldfin/lib/index.js';
  import {
    addGraphNodeFromConnector,
    connectorSelectItems,
    graphEditorStore
  } from './editor-store.svelte.js';

  let open = $state(false);
  let query = $state('');
  const hasFile = $derived(graphEditorStore.draft?.nodes.some((node) => node.operation === 'file'));
  const items = $derived([
    { value: 'file', label: 'File', type: 'Built-in' },
    ...connectorSelectItems(),
    { value: 'toon-json', label: 'TOON → JSON', type: 'Built-in' },
    { value: 'display', label: 'Display', type: 'Built-in' }
  ]);
  const matches = $derived(
    items.filter(({ label, type }) =>
      (label + ' ' + type).toLowerCase().includes(query.trim().toLowerCase())
    )
  );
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
            disabled={graphEditorStore.saving || (item.value === 'file' && hasFile)}
            onclick={() => {
              open = false;
              addGraphNodeFromConnector(item.value);
            }}
          >
            <span>{item.label}</span>
            <Pill>{item.type}{item.value === 'file' && hasFile ? ' · Added' : ''}</Pill>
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
</style>
