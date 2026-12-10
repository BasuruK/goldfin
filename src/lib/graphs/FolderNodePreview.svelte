<script lang="ts">
  import { Icon } from '$goldfin/lib/index.js';
  import { graphEdges } from '../graph-model.ts';
  import type { SavedWorkflow } from './api.ts';

  const previewHeight = 158;
  let { nodes }: { nodes: SavedWorkflow['nodes'] } = $props();

  // Past three nodes, the third slot becomes a stack that stands for the rest.
  const grouped = $derived(nodes.length > 3);
  const visible = $derived(nodes.slice(0, grouped ? 2 : 3));
  const slots = $derived(grouped ? 3 : visible.length);
  const nodeWidth = $derived(slots === 3 ? 31 : 49);
  const centerY = $derived(slots === 3 ? [46, 58, 64] : [46, 72]);
  const slotX = (index: number) => (index + 0.5) * 100 / slots;
  const positions = $derived(visible.map((node, index) => ({ node, index, x: slotX(index), y: centerY[index] ?? 50 })));
  const byId = $derived(new Map(positions.map(position => [position.node.id, position])));
  const wires = $derived(graphEdges(visible).flatMap(edge => {
    const source = byId.get(edge.source);
    const target = byId.get(edge.target);
    if (!source || !target || source === target) return [];

    const offset = Math.sign(target.x - source.x) * nodeWidth / 2;
    const sourceX = source.x + offset;
    const targetX = target.x - offset;
    const middle = (source.x + target.x) / 2;
    const start = `M ${sourceX} ${source.y}`;
    // Route a wire between the outer nodes above the middle node.
    const overMiddle = Math.abs(target.index - source.index) > 1;
    const path = overMiddle
      ? `${start} C ${sourceX} 18, ${middle} 18, ${middle} 18 S ${targetX} 18, ${targetX} ${target.y}`
      : `${start} C ${middle} ${source.y}, ${middle} ${target.y}, ${targetX} ${target.y}`;
    return [{
      id: edge.id,
      label: `${source.node.name} connects to ${target.node.name}`,
      path
    }];
  }));
</script>

<div class="folder-preview" dir="ltr" style:block-size={`${previewHeight}px`}>
  {#if wires.length}
    <svg
      class="wires"
      viewBox={`0 0 100 ${previewHeight}`}
      preserveAspectRatio="none"
      role="img"
      aria-label={wires.map(wire => wire.label).join('. ')}
    >
      {#each wires as wire (wire.id)}
        <path class="wire" d={wire.path} />
        <path class="wire-pulse" d={wire.path} pathLength="100" />
      {/each}
    </svg>
  {/if}
  <ul class="nodes" aria-label="Node preview">
    {#each positions as { node, x, y } (node.id)}
      <li class="node" style:inset-inline-start={`${x}%`} style:inset-block-start={`${y}px`} style:inline-size={`${nodeWidth}%`}>
        <span class="node-icon" aria-hidden="true"><Icon name="panel" size={20} /></span>
        <span class="node-name" dir="auto" title={node.name}>{node.name}</span>
      </li>
    {/each}
    {#if grouped}
      <li class="node stack" style:inset-inline-start={`${slotX(2)}%`} style:inset-block-start={`${centerY[2]}px`} style:inline-size={`${nodeWidth}%`}>
        <span class="node-name">+{nodes.length - 2} more</span>
      </li>
    {/if}
  </ul>
</div>

<style>
  .folder-preview {
    position: relative;
    margin-inline: 12px;
  }

  .wires {
    position: absolute;
    inset: 0;
    inline-size: 100%;
    block-size: 100%;
    fill: none;
    stroke-linecap: round;
  }

  .wire,
  .wire-pulse {
    vector-effect: non-scaling-stroke;
    stroke-width: 2px;
  }

  .wire { stroke: var(--folder-foot); }

  .wire-pulse {
    opacity: 0;
    stroke: oklch(100% 0 none);
    stroke-dasharray: 24 76;
  }

  .nodes { margin: 0; padding: 0; list-style: none; }

  .node {
    position: absolute;
    translate: -50% -50%;
    box-sizing: border-box;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    place-items: center;
    align-content: center;
    gap: 2px;
    block-size: 62px;
    padding-inline: 2px;
    border: 1px solid var(--uline);
    border-radius: var(--radius-control);
    background: var(--uhead);
    color: var(--ufg);
    text-align: center;
  }

  .node::before,
  .node::after {
    content: '';
    position: absolute;
    inset-block-start: 50%;
    translate: 0 -50%;
    inline-size: 6px;
    block-size: 6px;
    box-sizing: border-box;
    border: 1px solid var(--folder-top);
    border-radius: 50%;
    background: var(--folder-base);
  }

  .stack {
    /* Two offset sheets behind the card read as a pile of nodes. */
    box-shadow: 4px 4px 0 -1px var(--uhead), 4px 4px 0 var(--uline), 8px 8px 0 -1px var(--uhead), 8px 8px 0 var(--uline);
  }

  .stack::before,
  .stack::after { display: none; }

  .node::before { inset-inline-start: -4px; }
  .node::after { inset-inline-end: -4px; }

  .node-icon {
    display: grid;
    place-items: center;
    inline-size: 25px;
    block-size: 25px;
    border-radius: calc(var(--radius-control) / 2);
    background: var(--uwell);
    color: var(--key);
  }

  .node-name {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow: clip;
    overflow-wrap: anywhere;
    font: 600 14px/14px var(--font-ui);
  }

  @media (hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference) {
    .folder-preview { transition: translate var(--duration-menu) var(--ease-out); }
    :global(.folder-card:hover) .folder-preview { translate: 0 -8px; }
    :global(.folder-card:hover) .wire-pulse {
      opacity: 1;
      animation: wire-flow 1s linear infinite;
    }
  }

  @keyframes wire-flow {
    from { stroke-dashoffset: 100; }
    to { stroke-dashoffset: 0; }
  }
</style>
