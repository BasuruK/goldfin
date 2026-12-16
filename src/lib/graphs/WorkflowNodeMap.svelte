<script lang="ts">
  import { graphEdges, layeredLayout, type GraphPosition } from '../graph-model.ts';
  import { draftFromSaved, type SavedWorkflow } from '../workflows/api.ts';

  const { graph, open }: { graph: SavedWorkflow; open: boolean } = $props();
  const layers = $derived(layeredLayout(draftFromSaved(graph)).slice(0, 5));
  const compact = $derived(layers.length === 5 || layers.some((layer) => layer.length > 2));
  const size = $derived(compact ? 18 : 26);
  const positions = $derived.by(() => {
    const points: [string, GraphPosition][] = [];
    // Leave the top right corner clear for Delete when a branch reaches the last column.
    const width = layers.at(-1)?.length === 1 ? 152 : 122;
    const step = Math.min(58, width / Math.max(1, layers.length - 1));
    for (const [column, layer] of layers.entries()) {
      const x = 18 + width / 2 + (column - (layers.length - 1) / 2) * step;
      const visible = layer.slice(0, 3);
      for (const [row, id] of visible.entries()) {
        const y = 46 + (row - (visible.length - 1) / 2) * (visible.length === 2 ? 42 : 23);
        points.push([id, { x, y }]);
      }
    }
    return new Map(points);
  });
  const wires = $derived.by(() => {
    const names = new Map(graph.nodes.map((node) => [node.id, node.name]));
    return graphEdges(graph.nodes).flatMap(({ id, source, target }) => {
      const from = positions.get(source);
      const to = positions.get(target);
      if (!from || !to) return [];
      const mid = (from.x + to.x) / 2;
      const d = `M${from.x} ${from.y} C${mid} ${from.y} ${mid} ${to.y} ${to.x} ${to.y}`;
      return [{ id, d, label: `${names.get(source)} to ${names.get(target)}` }];
    });
  });
</script>

<div class="preview">
  {#if positions.size}
    <svg
      viewBox="0 0 190 88"
      class:open
      role="img"
      aria-label={`Node map · ${positions.size} of ${graph.nodes.length} nodes. ${wires.map((wire) => wire.label).join('. ')}`}
    >
      {#each wires as wire (wire.id)}
        <path d={wire.d} />
      {/each}
      {#each positions as [id, { x, y }] (id)}
        <rect x={x - size / 2} y={y - size / 2} width={size} height={size} rx={size / 4} />
        <circle cx={x} cy={y} r={compact ? 2 : 3} />
      {/each}
      {#if positions.size < graph.nodes.length}
        <text x="190" y="77" text-anchor="end">+{graph.nodes.length - positions.size}</text>
      {/if}
    </svg>
  {/if}
</div>

<style>
  .preview {
    align-self: start;
    block-size: 158px;
    text-align: center;
    color: oklch(100% 0 none);
  }
  svg {
    margin-block-start: 5px;
    inline-size: 84%;
    block-size: 88px;
    overflow: visible;
  }
  path {
    fill: none;
    stroke: currentColor;
    stroke-width: 2;
  }
  rect {
    fill: var(--folder-base);
    stroke: currentColor;
    stroke-width: 1.5;
  }
  circle,
  text {
    fill: currentColor;
  }
  text {
    font: 600 13px var(--font-ui);
  }
  .open {
    transform: scale(1.1);
  }
  @media (prefers-reduced-motion: no-preference) {
    svg {
      transition: transform var(--duration-menu) var(--ease-out);
    }
  }
</style>
