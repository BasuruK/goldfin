<script lang="ts">
  import { Icon } from '$goldfin/lib/index.js';
  import { connectorStore } from './store.svelte.js';

  $effect(() => {
    if (!connectorStore.saveNotice) return;
    const timeout = setTimeout(() => {
      connectorStore.saveNotice = '';
    }, 6_000);
    return () => clearTimeout(timeout);
  });
</script>

<div class="connector-toast" role="status">
  {#if connectorStore.saveNotice}
    <p class="note">
      <span class="success-icon" aria-hidden="true"><Icon name="check" size={16} /></span>
      {connectorStore.saveNotice}
    </p>
  {/if}
</div>

<style>
  .connector-toast {
    position: fixed;
    z-index: 70;
    inset-inline-end: 16px;
    inset-block-end: max(16px, env(safe-area-inset-bottom));
    max-inline-size: min(360px, calc(100% - 32px));
    pointer-events: none;
  }

  .note {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    align-items: center;
    gap: 10px;
    margin: 0;
    color: var(--ufg);
    box-shadow: var(--urunshadow);
    overflow-wrap: anywhere;
  }

  .success-icon {
    display: grid;
    color: var(--ok);
  }
</style>
