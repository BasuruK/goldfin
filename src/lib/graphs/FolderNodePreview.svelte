<script lang="ts">
  import { Icon } from '$goldfin/lib/index.js';
  import { graphEdges } from '../graph-model.ts';
  import type { SavedWorkflow } from './api.ts';

  const previewHeight = 158;
  let { nodes }: { nodes: SavedWorkflow['nodes'] } = $props();

  // Past three nodes the folder rests as one pile; hover fans out three and wires the rest as a smaller pile.
  const grouped = $derived(nodes.length > 3);
  const visible = $derived(nodes.slice(0, 3));
  const nodeWidth = $derived(visible.length === 3 ? 31 : 49);
  const centerY = $derived(grouped ? [50, 60, 54] : visible.length === 3 ? [46, 58, 64] : [46, 72]);
  const moreY = 104;
  const positions = $derived(visible.map((node, index) => ({
    node,
    index,
    x: (index + 0.5) * 100 / visible.length,
    y: centerY[index] ?? 50
  })));
  const byId = $derived(new Map(positions.map(position => [position.node.id, position])));
  const wires = $derived.by(() => {
    // Route a wire between the outer nodes above the middle node.
    const arcY = (centerY[1] ?? 50) - 40;
    const list = graphEdges(visible).flatMap(edge => {
      const source = byId.get(edge.source);
      const target = byId.get(edge.target);
      if (!source || !target || source === target) return [];

      const offset = Math.sign(target.x - source.x) * nodeWidth / 2;
      const sourceX = source.x + offset;
      const targetX = target.x - offset;
      const middle = (source.x + target.x) / 2;
      const start = `M ${sourceX} ${source.y}`;
      const overMiddle = Math.abs(target.index - source.index) > 1;
      const path = overMiddle
        ? `${start} C ${sourceX} ${arcY}, ${middle} ${arcY}, ${middle} ${arcY} S ${targetX} ${arcY}, ${targetX} ${target.y}`
        : `${start} C ${middle} ${source.y}, ${middle} ${target.y}, ${targetX} ${target.y}`;
      return [{
        id: edge.id,
        label: `${source.node.name} connects to ${target.node.name}`,
        path
      }];
    });
    const last = positions[2];
    if (grouped && last) {
      list.push({
        id: 'more',
        label: `${last.node.name} connects to ${nodes.length - 3} more`,
        path: `M ${last.x} ${last.y + 31} L ${last.x} ${moreY - 14}`
      });
    }
    return list;
  });
</script>

<div class="folder-preview" class:grouped dir="ltr" style:block-size={`${previewHeight}px`}>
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
      <li class="node stack" style:inset-inline-start={`${positions[2]?.x}%`} style:inset-block-start={`${moreY}px`} style:inline-size={`${nodeWidth * 0.9}%`}>
        <span class="node-name">+{nodes.length - 3} more</span>
      </li>
    {/if}
  </ul>
  {#if grouped}
    <div class="pile" aria-hidden="true"><Icon name="panel" size={20} /></div>
  {/if}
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
    block-size: 28px;
    box-shadow: 3px 3px 0 -1px var(--uhead), 3px 3px 0 var(--uline), 6px 6px 0 -1px var(--uhead), 6px 6px 0 var(--uline);
  }

  .pile {
    position: absolute;
    inset-block-start: 50px;
    inset-inline-start: 50%;
    translate: -50% -50%;
    display: none;
    place-items: center;
    inline-size: 40%;
    block-size: 62px;
    box-sizing: border-box;
    border: 1px solid var(--uline);
    border-radius: var(--radius-control);
    background: var(--uhead);
    color: var(--key);
    /* Three sheets fanned behind the top card. */
    box-shadow: 5px 5px 0 -1px var(--uhead), 5px 5px 0 var(--uline), -5px 4px 0 -1px var(--uhead), -5px 4px 0 var(--uline), 10px 9px 0 -1px var(--uhead), 10px 9px 0 var(--uline);
  }

  .stack .node-name {
    -webkit-line-clamp: 1;
    line-clamp: 1;
    white-space: nowrap;
    font-size: 12px;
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

  /* Touch and keyboard have no hover, so they always see the expanded graph. */
  @media (hover: hover) and (pointer: fine) {
    .grouped .pile { display: grid; }
    .grouped .nodes,
    .grouped .wires { opacity: 0; }
    :global(.folder-card:hover) .grouped .nodes,
    :global(.folder-card:hover) .grouped .wires { opacity: 1; }
    :global(.folder-card:hover) .pile { opacity: 0; }
  }

  @media (hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference) {
    .grouped .pile,
    .grouped .nodes,
    .grouped .wires { transition: opacity var(--duration-menu) var(--ease-out); }
    .folder-preview {
      transform-origin: 50% 100%;
      /* Slight overshoot so the sheets spring out of the folder. */
      transition: translate 320ms cubic-bezier(0.34, 1.4, 0.64, 1), rotate 320ms cubic-bezier(0.34, 1.4, 0.64, 1);
    }
    :global(.folder-card:hover) .folder-preview { translate: 0 -50px; rotate: -7deg; }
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
