<script lang="ts">
  import { badgeForProvider, type WorkflowNodeDraft } from './api.ts';
  import { dagGeometry } from './graph-geometry.ts';
  import type { NodeOutcomeTone } from './probe-view.ts';

  let {
    nodes,
    providerType,
    selectedId = null,
    outcomes = {},
    sinkIds = {},
    onselect
  }: {
    nodes: WorkflowNodeDraft[];
    providerType: (connectorId: string) => string | undefined;
    selectedId?: string | null;
    outcomes?: Record<string, { tone: NodeOutcomeTone; text: string }>;
    sinkIds?: Record<string, true>;
    onselect?: (id: string) => void;
  } = $props();

  const markerId = `dag-arrow-${crypto.randomUUID()}`;
  const geo = $derived(dagGeometry(nodes));
  const edges = $derived(
    nodes.flatMap(node => node.inputNodeIds.map(fromId => ({ from: fromId, to: node.id })))
  );

  function kindBadge(connectorId: string): string {
    const provider = providerType(connectorId);
    if (!provider) return 'No Connector';
    return badgeForProvider(provider);
  }

  function nodeAria(node: WorkflowNodeDraft): string {
    const kind = kindBadge(node.connectorId);
    const name = node.name.trim() || 'Unnamed';
    const sink = sinkIds[node.id] ? ', output' : '';
    const status = outcomes[node.id]?.text;
    return `${name}, ${kind} node${sink}${status ? `, ${status}` : ''}`;
  }
</script>

{#if nodes.length === 0}
  <p class="dag-empty">Add a node to start the Workflow.</p>
{:else}
  <div class="dag-wrap" style:--dag-w="{geo.width}px" style:--dag-h="{geo.height}px">
    <svg
      class="dag-svg"
      width={geo.width}
      height={geo.height}
      role="img"
      aria-label="Workflow graph"
    >
      <defs>
        <marker
          id={markerId}
          viewBox="0 0 10 10"
          refX="9"
          refY="5"
          markerWidth="6"
          markerHeight="6"
          orient="auto-start-reverse"
        >
          <path d="M 0 0 L 10 5 L 0 10 z" fill="var(--ufg3)" />
        </marker>
      </defs>
      {#each edges as edge (edge.from + '→' + edge.to)}
        {@const from = geo.positions[edge.from]}
        {@const to = geo.positions[edge.to]}
        {#if from && to}
          <path
            class="dag-edge"
            d="M {from.x + from.w / 2} {from.y + from.h} C {from.x + from.w / 2} {from.y + from.h + 24}, {to.x + to.w / 2} {to.y - 24}, {to.x + to.w / 2} {to.y}"
            marker-end="url(#{markerId})"
          />
        {/if}
      {/each}
    </svg>
  <div class="dag-nodes" style:inline-size="{geo.width}px" style:block-size="{geo.height}px">
      {#each nodes as node (node.id)}
        {@const pos = geo.positions[node.id]}
        {@const outcome = outcomes[node.id]}
        {#if pos}
          <button
            type="button"
            class="dag-node"
            class:selected={selectedId === node.id}
            class:not-reached={outcome?.tone === 'muted'}
            style:left="{pos.x}px"
            style:top="{pos.y}px"
            style:inline-size="{pos.w}px"
            style:min-block-size="{pos.h}px"
            aria-pressed={selectedId === node.id}
            title={node.name.trim() || node.id}
            aria-label={nodeAria(node)}
            onclick={() => onselect?.(node.id)}
          >
            <span class="dag-kind">
              {kindBadge(node.connectorId)}
              {#if sinkIds[node.id]}<span class="dag-sink">output</span>{/if}
            </span>
            <span class="dag-name">{node.name.trim() || 'Unnamed'}</span>
            {#if outcome}
              <span class="dag-status" data-tone={outcome.tone}>
                <span class="dag-dot" aria-hidden="true"></span>
                {outcome.text}
              </span>
            {/if}
          </button>
        {/if}
      {/each}
    </div>
  </div>
{/if}

<style>
  .dag-empty {
    margin: 0;
    padding: 24px;
    text-align: center;
    color: var(--ufg3);
    font-size: 13px;
  }
  .dag-wrap {
    position: relative;
    margin: 0;
    min-inline-size: var(--dag-w);
    min-block-size: var(--dag-h);
  }
  .dag-svg {
    display: block;
    margin-inline: auto;
  }
  .dag-edge {
    stroke: var(--ufg3);
    stroke-width: 1.25;
    fill: none;
  }
  .dag-nodes {
    position: absolute;
    inset: 0;
    margin-inline: auto;
  }
  .dag-node {
    position: absolute;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: auto auto auto;
    align-content: start;
    gap: 2px;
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
  .dag-node.selected {
    background: var(--uhl);
    border-color: var(--ufg);
  }
  .dag-node.not-reached {
    border-style: dashed;
    opacity: 0.7;
  }
  @media (hover: hover) and (pointer: fine) {
    .dag-node:hover {
      border-color: var(--ufg3);
    }
  }
  .dag-node:active {
    background-image: linear-gradient(var(--hover), var(--hover));
  }
  .dag-kind {
    grid-column: 1;
    font: 600 10px var(--font-mono);
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--ufg3);
    display: flex;
    gap: 6px;
    align-items: center;
  }
  .dag-sink {
    color: var(--ufg2);
    text-transform: lowercase;
  }
  .dag-name {
    grid-column: 1;
    font: 600 13px var(--font-ui);
    color: var(--ufg);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dag-status {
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
  .dag-dot {
    inline-size: 6px;
    block-size: 6px;
    border-radius: 50%;
    background: currentColor;
  }
  .dag-status[data-tone='ok'] {
    color: var(--ok);
  }
  .dag-status[data-tone='warn'] {
    color: var(--warn);
  }
  .dag-status[data-tone='bad'] {
    color: var(--bad);
  }
  .dag-status[data-tone='muted'] {
    color: var(--ufg3);
  }
</style>