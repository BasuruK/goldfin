<script lang="ts">
  import type { WorkflowProbeNode } from './api.ts';
  import { formatDuration } from './probe-view.ts';

  let {
    nodes,
    probeNodes,
    onselect
  }: {
    nodes: { id: string; name: string; kind: string }[];
    probeNodes: WorkflowProbeNode[];
    onselect?: (id: string) => void;
  } = $props();

  const byId = $derived(Object.fromEntries(probeNodes.map((n) => [n.nodeId, n])));
</script>

<div class="wf-waterfall" role="group" aria-label="Probe timing by node">
  {#each nodes as node (node.id)}
    {@const item = byId[node.id]}
    {#if item}
      <button
        type="button"
        class="wf-waterfall-seg"
        data-kind={item.kind}
        data-failed={item.status === 'failed' ? 'true' : 'false'}
        style:flex="{item.durationMs} 1 0"
        aria-label="{node.name}, {formatDuration(item.durationMs)}"
        onclick={() => onselect?.(node.id)}
      ></button>
    {/if}
  {/each}
</div>

<style>
  .wf-waterfall {
    display: flex;
    gap: 2px;
    block-size: 8px;
    border-radius: 999px;
    overflow: clip;
    background: var(--urunwell);
  }
  .wf-waterfall-seg {
    min-inline-size: 6px;
    border: 0;
    padding: 0;
    border-radius: 2px;
    cursor: pointer;
    background: var(--ufg3);
  }
  .wf-waterfall-seg[data-kind='llm'] {
    background: var(--key);
  }
  .wf-waterfall-seg[data-failed='true'] {
    background: var(--bad);
    background-image: repeating-linear-gradient(
      135deg,
      transparent 0 3px,
      oklch(0% 0 none / 0.25) 3px 5px
    );
  }
  .wf-waterfall-seg:focus-visible {
    outline: 2px solid var(--ufg);
    outline-offset: 2px;
  }
</style>
