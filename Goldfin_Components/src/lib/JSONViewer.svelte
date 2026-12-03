<script lang="ts">
  import { tick, untrack } from 'svelte';
  import { safeStringify } from './format.js';
  import {
    countChildItems,
    nodeRange,
    toggleFold,
    hiddenLines,
    unfoldAncestors
  } from './json.js';
  import JSONLine from './JSONLine.svelte';
  let {
    value = {},
    label = 'JSON output',
    fill = false,
    clampStrings,
    activeLine = null
  }: {
    value?: unknown;
    label?: string;
    fill?: boolean;
    clampStrings?: number;
    activeLine?: number | null;
  } = $props();
  const text = $derived(safeStringify(value));
  let folded = $state(new Set<number>());
  $effect(() => {
    text;
    folded = new Set();
  });
  let expandedStrings = $state(new Set<number>());
  $effect(() => {
    text;
    expandedStrings = new Set();
  });
  const lines = $derived(text.split('\n'));
  const counts = $derived(countChildItems(lines));
  const rows = $derived(lines.map((line, index) => ({ ...nodeRange(lines, index), line })));
  const hidden = $derived(hiddenLines(rows, folded));
  const toggle = (index: number) => {
    folded = toggleFold(folded, index);
  };
  let bodyEl = $state<HTMLDivElement | null>(null);
  function sameFold(a: Set<number>, b: Set<number>): boolean {
    if (a.size !== b.size) return false;
    for (const index of a) if (!b.has(index)) return false;
    return true;
  }
  $effect(() => {
    const line = activeLine;
    const currentRows = rows;
    const container = bodyEl;
    if (line === null || line === undefined || !container) return;
    const previous = untrack(() => folded);
    const next = unfoldAncestors(currentRows, previous, line);
    if (!sameFold(previous, next)) folded = next;
    const targetLine = line;
    void (async () => {
      await tick();
      const row = container.querySelector(`[data-line="${targetLine}"]`);
      if (!row || activeLine !== targetLine) return;
      const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
      row.scrollIntoView({ block: 'center', behavior: reduceMotion ? 'auto' : 'smooth' });
    })();
  });
  export function collapseAll() {
    const next = new Set<number>();
    rows.forEach((row, index) => {
      if (row.opens && index !== 0) next.add(index);
    });
    folded = next;
  }
  export function expandAll() {
    folded = new Set();
  }
  function toggleStringExpand(index: number) {
    const next = new Set(expandedStrings);
    if (next.has(index)) next.delete(index);
    else next.add(index);
    expandedStrings = next;
  }
</script>

<div class="jsonbox gf-json" class:fill role="region" aria-label={label}>
  <div class="gf-json-body" bind:this={bodyEl}>
    {#each rows as { line, opens }, index (index)}
      {#if !hidden[index]}
        <JSONLine
          {line}
          {index}
          {opens}
          folded={folded.has(index)}
          count={counts[index]}
          clampAt={clampStrings}
          stringExpanded={expandedStrings.has(index)}
          active={activeLine === index}
          ontoggle={toggle}
          onexpandstring={toggleStringExpand}
        />
      {/if}
    {/each}
  </div>
</div>

<style>
  .jsonbox {
    position: relative;
    min-block-size: 120px;
    overflow: auto;
    padding: 10px 0;
    border: 1px solid var(--uoutline);
    border-radius: 10px;
    background: var(--uout);
    font: 400 12.5px/1.7 var(--font-mono);
  }
  .jsonbox.fill {
    block-size: 100%;
    min-block-size: 0;
  }
  .gf-json-body {
    max-block-size: 320px;
    overflow: auto;
    overscroll-behavior: contain;
  }
  .jsonbox.fill .gf-json-body {
    max-block-size: none;
    overflow: visible;
  }
</style>