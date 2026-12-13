<script lang="ts">
  import { EdgeLabel, getSmoothStepPath, type EdgeProps, type Edge } from '@xyflow/svelte';
  import { Icon } from '$goldfin/lib/index.js';

  type Wire = Edge<{ label: string; remove?: () => void }>;
  let props: EdgeProps<Wire> = $props();
  const marker = $props.id();
  const route = $derived(
    getSmoothStepPath({
      sourceX: props.sourceX,
      sourceY: props.sourceY,
      sourcePosition: props.sourcePosition,
      targetX: props.targetX,
      targetY: props.targetY,
      targetPosition: props.targetPosition,
      borderRadius: 14,
      offset: 24
    })
  );
  let line: SVGPathElement;
  let center = $state({ x: 0, y: 0 });
  $effect(() => {
    void route;
    const point = line.getPointAtLength(line.getTotalLength() / 2);
    center = { x: point.x, y: point.y };
  });

  function draw(node: SVGPathElement) {
    const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    const duration = parseFloat(getComputedStyle(node).getPropertyValue('--duration-ui'));
    return {
      duration: reduced || !props.data?.remove ? 0 : duration,
      css: (t: number) => 'stroke-dasharray:1;stroke-dashoffset:' + (1 - t) + ';opacity:' + t
    };
  }
</script>

<defs>
  <marker
    id={marker}
    markerUnits="userSpaceOnUse"
    orient="auto"
    markerWidth="11"
    markerHeight="12"
    refX="9"
    refY="6"
    overflow="visible"
  >
    <path
      d="M1 1 L9 6 L1 11"
      fill="none"
      stroke="var(--ufg2)"
      stroke-width="2"
      stroke-linejoin="round"
      stroke-linecap="round"
    />
  </marker>
</defs>
<path
  bind:this={line}
  class="svelte-flow__edge-path"
  d={route[0]}
  fill="none"
  marker-end={'url(#' + marker + ')'}
  pathLength="1"
  transition:draw|global
/>
<path
  class="svelte-flow__edge-interaction"
  d={route[0]}
  fill="none"
  stroke="transparent"
  stroke-width="16"
/>
{#if props.data?.remove}
  <EdgeLabel x={center.x} y={center.y} transparent>
    <button
      type="button"
      class="nodrag nopan"
      aria-label={'Disconnect ' + props.data.label}
      title="Remove connection"
      onclick={props.data.remove}
    >
      <Icon name="close" size={12} />
    </button>
  </EdgeLabel>
{/if}

<style>
  button {
    display: grid;
    place-items: center;
    inline-size: 22px;
    block-size: 22px;
    padding: 0;
    border: 1px solid var(--ufg3);
    border-radius: 50%;
    color: var(--ufg2);
    background: var(--uhead);
    cursor: pointer;
  }
  button:focus-visible {
    color: var(--bad);
    border-color: currentColor;
  }
  @media (hover: hover) and (pointer: fine) {
    button:hover {
      color: var(--bad);
      border-color: currentColor;
    }
  }
</style>
