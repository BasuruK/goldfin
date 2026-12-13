<script lang="ts">
  import { glyphForName, outlines } from './icons.js';

  let { name = 'chevron', size = undefined }: { name?: string; size?: number } = $props();

  const path = $derived(outlines.get(name));
  const glyph = $derived(glyphForName(name));
</script>

{#if path}
  <svg
    class="icon"
    style:--icon-size={size !== undefined ? `${size}px` : undefined}
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="1.8"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    <path d={path} />
  </svg>
{:else}
  <span
    class="icon lni lni-{glyph}"
    style:--icon-size={size !== undefined ? `${size}px` : undefined}
    aria-hidden="true"
  ></span>
{/if}

<style>
  .icon {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: var(--icon-size, 16px);
    block-size: var(--icon-size, 16px);
    font-size: var(--icon-size, 16px);
    line-height: 1;
    color: inherit;
  }
</style>
