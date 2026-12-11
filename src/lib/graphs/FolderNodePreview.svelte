<script lang="ts">
  import { Spring, prefersReducedMotion } from 'svelte/motion';
  import { MediaQuery } from 'svelte/reactivity';
  import { Icon } from '$goldfin/lib/index.js';
  import { graphEdges } from '../graph-model.ts';
  import type { SavedWorkflow } from './api.ts';

  type Place = { x: number; y: number; angle: number };

  const previewHeight = 158;
  const nodeHeight = 93;
  const moreHeight = 28;
  // Each resting sheet sits a little off the one above it, like a stack of paper.
  const restOffsets: Place[] = [
    { x: 0, y: 0, angle: -3 },
    { x: 5, y: 3, angle: 4 },
    { x: -4, y: 5, angle: -6 },
    { x: 8, y: 8, angle: 7 }
  ];
  const restCenterY = 48;
  // The resting stack is half again as large, so it reads as papers tucked in the folder.
  const restScale = 1.5;

  let { nodes, open = false }: { nodes: SavedWorkflow['nodes']; open?: boolean } = $props();

  let width = $state(0);
  // Touch has no hover, so it always sees the spread graph.
  const canHover = new MediaQuery('(hover: hover) and (pointer: fine)');
  const target = $derived(open || !canHover.current ? 1 : 0);
  const spring = Spring.of(() => target, { stiffness: 0.14, damping: 0.5 });
  const t = $derived(prefersReducedMotion.current ? target : spring.current);

  const visible = $derived(nodes.slice(0, 3));
  const more = $derived(Math.max(0, nodes.length - 3));
  const nodeWidth = $derived(width * (visible.length === 3 ? 0.31 : visible.length === 2 ? 0.4 : 0.49));
  const moreWidth = $derived(nodeWidth * 0.9);

  // Spread out of the folder: first to the top left, middle to the top centre, last to the top right.
  const openPlaces = $derived.by((): Place[] => {
    const half = nodeWidth / 2;
    if (visible.length === 3) {
      return [
        { x: half, y: 32, angle: -9 },
        { x: width / 2, y: 26, angle: -2 },
        { x: width - half, y: 32, angle: 8 }
      ];
    }
    if (visible.length === 2) return [{ x: half, y: 32, angle: -8 }, { x: width - half, y: 28, angle: 7 }];
    return [{ x: width / 2, y: 28, angle: -4 }];
  });

  const mix = (from: number, to: number) => from + (to - from) * t;
  // Spread nodes keep their full height but narrow to fit side by side.
  const zoom = $derived(mix(restScale, 1));
  const restPlace = (index: number): Place => {
    const offset = restOffsets[index] ?? { x: 0, y: 0, angle: 0 };
    return { x: width / 2 + offset.x, y: restCenterY + offset.y, angle: offset.angle };
  };
  const place = (rest: Place, spread: Place): Place => ({
    x: mix(rest.x, spread.x),
    y: mix(rest.y, spread.y),
    angle: mix(rest.angle, spread.angle)
  });

  const positions = $derived(visible.map((node, index) => ({
    node,
    index,
    ...place(restPlace(index), openPlaces[index] ?? restPlace(index))
  })));
  const morePlace = $derived.by(() => {
    const last = openPlaces[2];
    const spread = last
      // Over the last node's lower corner so it stays above the folder front.
      ? { x: width - moreWidth / 2 + 8, y: last.y + nodeHeight / 2, angle: 4 }
      : restPlace(3);
    return place(restPlace(3), spread);
  });

  const radians = (angle: number) => angle * Math.PI / 180;
  // A point on the node's rim, turned with the node: side ±1 is a port, end ±1 is the bottom or top.
  function rim(at: Place, nodeW: number, nodeH: number, side: number, end = 0) {
    const cos = Math.cos(radians(at.angle));
    const sin = Math.sin(radians(at.angle));
    const dx = side * nodeW / 2;
    const dy = end * nodeH / 2;
    return { x: at.x + dx * cos - dy * sin, y: at.y + dx * sin + dy * cos };
  }

  const byId = $derived(new Map(positions.map(position => [position.node.id, position])));
  const wires = $derived.by(() => {
    const list = graphEdges(visible).flatMap(edge => {
      const source = byId.get(edge.source);
      const target = byId.get(edge.target);
      if (!source || !target || source === target) return [];

      const direction = Math.sign(target.x - source.x) || 1;
      const start = rim(source, nodeWidth * zoom, nodeHeight, direction);
      const end = rim(target, nodeWidth * zoom, nodeHeight, -direction);
      let path: string;
      if (Math.abs(target.index - source.index) > 1) {
        // Arc over the middle node instead of crossing it.
        const high = Math.min(...positions.map(position => position.y)) - nodeHeight / 2 - 50;
        path = `M ${start.x} ${start.y} C ${start.x + direction * 24} ${high}, ${end.x - direction * 24} ${high}, ${end.x} ${end.y}`;
      } else {
        const bend = (end.x - start.x) / 2;
        path = `M ${start.x} ${start.y} C ${start.x + bend} ${start.y}, ${end.x - bend} ${end.y}, ${end.x} ${end.y}`;
      }
      return [{ id: edge.id, label: `${source.node.name} connects to ${target.node.name}`, path }];
    });
    // Wire each shown node that really connects to one folded into the stack, from that node.
    const linked = new Set(graphEdges(nodes)
      .filter(edge => byId.has(edge.source) !== byId.has(edge.target))
      .map(edge => byId.get(edge.source) ?? byId.get(edge.target)));
    for (const shown of positions.filter(position => linked.has(position))) {
      const start = rim(shown, nodeWidth * zoom, nodeHeight, 0, 1);
      const end = rim(morePlace, moreWidth * zoom, moreHeight * zoom, 0, -1);
      const bend = (end.y - start.y) / 2;
      list.push({
        id: `more-${shown.node.id}`,
        label: `${shown.node.name} connects to the ${more} more`,
        path: `M ${start.x} ${start.y} C ${start.x} ${start.y + bend}, ${end.x} ${end.y - bend}, ${end.x} ${end.y}`
      });
    }
    return list;
  });
</script>

<div class="folder-preview" dir="ltr" style:block-size={`${previewHeight}px`} bind:clientWidth={width}>
  {#if wires.length && width}
    <svg
      class="wires"
      viewBox={`0 0 ${width} ${previewHeight}`}
      style:opacity={Math.min(1, Math.max(0, t))}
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
    {#each positions as { node, index, x, y, angle } (node.id)}
      <li
        class="node"
        style:inset-inline-start={`${x}px`}
        style:inset-block-start={`${y}px`}
        style:inline-size={`${nodeWidth * zoom}px`}
        style:rotate={`${angle}deg`}
        style:--zoom={zoom}
        style:z-index={4 - index}
      >
        <span class="node-icon" aria-hidden="true"><Icon name="panel" size={20 * zoom} /></span>
        <span class="node-name" dir="auto" title={node.name}>{node.name}</span>
      </li>
    {/each}
    {#if more}
      <li
        class="node stack"
        style:inset-inline-start={`${morePlace.x}px`}
        style:inset-block-start={`${morePlace.y}px`}
        style:inline-size={`${moreWidth}px`}
        style:rotate={`${morePlace.angle}deg`}
        style:scale={zoom}
        style:z-index={t > 0.5 ? 5 : 0}
      >
        <span class="node-name">+{more} more</span>
      </li>
    {/if}
  </ul>
</div>

<style>
  .folder-preview {
    position: relative;
    /* Keep the nodes' z-order inside the preview so the folder front still covers them. */
    isolation: isolate;
    margin-inline: 12px;
  }

  .wires {
    position: absolute;
    inset: 0;
    inline-size: 100%;
    block-size: 100%;
    overflow: visible;
    fill: none;
    stroke-linecap: round;
  }

  .wire,
  .wire-pulse { stroke-width: 2px; }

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
    block-size: 93px;
    padding-inline: 2px;
    border: 1px solid var(--uline);
    border-radius: var(--radius-control, 10px);
    background: var(--uhead);
    color: var(--ufg);
    text-align: center;
    box-shadow: 0 2px 4px oklch(0% 0 none / 0.25);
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

  .node::before { inset-inline-start: -4px; }
  .node::after { inset-inline-end: -4px; }

  .stack {
    /* Two offset sheets behind the card read as a pile of nodes. */
    block-size: 28px;
    box-shadow: 3px 3px 0 -1px var(--uhead), 3px 3px 0 var(--uline), 6px 6px 0 -1px var(--uhead), 6px 6px 0 var(--uline);
  }

  .stack::before,
  .stack::after { display: none; }

  .stack .node-name {
    -webkit-line-clamp: 1;
    line-clamp: 1;
    white-space: nowrap;
    font-size: 12px;
  }

  .node-icon {
    display: grid;
    place-items: center;
    inline-size: calc(25px * var(--zoom, 1));
    block-size: calc(25px * var(--zoom, 1));
    border-radius: calc(var(--radius-control, 10px) / 2);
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
    font: 600 calc(14px * var(--zoom, 1)) / 1 var(--font-ui);
  }

  @media (hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference) {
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
