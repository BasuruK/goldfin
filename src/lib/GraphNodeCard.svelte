<script lang="ts">
  import { Handle, Position, type Node, type NodeProps } from '@xyflow/svelte';
  import type { GraphNodeCardData } from './graph-model.ts';

  let { data }: NodeProps<Node<GraphNodeCardData, 'graph'>> = $props();
</script>

<!-- The target handle stays connectable so the canvas can refuse a connection and say why. -->
<Handle type="target" position={Position.Top} />
<button
  type="button"
  class="graph-node"
  class:selected={data.selected}
  class:not-reached={data.outcome?.tone === 'muted'}
  aria-pressed={data.selected}
  title={data.name}
  aria-label={data.label}
  onclick={() => data.onselect(data.nodeId)}
>
  <span class="graph-node-kind">
    {data.badge}
    {#if data.sink}<span class="graph-node-sink">output</span>{/if}
  </span>
  <span class="graph-node-name">{data.name}</span>
  {#if data.outcome}
    <span class="graph-node-status" data-tone={data.outcome.tone}>
      <span class="graph-node-dot" aria-hidden="true"></span>
      {data.outcome.text}
    </span>
  {/if}
</button>
<Handle type="source" position={Position.Bottom} />

<style>
  .graph-node {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: auto auto auto;
    align-content: start;
    gap: 2px;
    inline-size: 200px;
    min-block-size: 96px;
    padding: 6px 10px;
    border: 1px solid var(--uline);
    border-radius: 8px;
    background: var(--uhead);
    text-align: start;
    cursor: pointer;
    transition:
      background-color var(--duration-press) ease,
      border-color var(--duration-press) ease;
  }
  .graph-node.selected {
    background: var(--uhl);
    border-color: var(--ufg);
  }
  .graph-node.not-reached {
    border-style: dashed;
    opacity: 0.7;
  }
  @media (hover: hover) and (pointer: fine) {
    .graph-node:hover {
      border-color: var(--ufg3);
    }
  }
  .graph-node:active {
    background-image: linear-gradient(var(--hover), var(--hover));
  }
  .graph-node-kind {
    grid-column: 1;
    font: 600 10px var(--font-mono);
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--ufg3);
    display: flex;
    gap: 6px;
    align-items: center;
  }
  .graph-node-sink {
    color: var(--ufg2);
    text-transform: lowercase;
  }
  .graph-node-name {
    grid-column: 1;
    font: 600 13px var(--font-ui);
    color: var(--ufg);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .graph-node-status {
    grid-column: 1;
    grid-row: 3;
    max-inline-size: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font: 500 11px var(--font-mono);
    font-variant-numeric: tabular-nums;
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .graph-node-dot {
    inline-size: 6px;
    block-size: 6px;
    border-radius: 50%;
    background: currentColor;
  }
  .graph-node-status[data-tone='ok'] {
    color: var(--ok);
  }
  .graph-node-status[data-tone='warn'] {
    color: var(--warn);
  }
  .graph-node-status[data-tone='bad'] {
    color: var(--bad);
  }
  .graph-node-status[data-tone='muted'] {
    color: var(--ufg3);
  }
</style>
