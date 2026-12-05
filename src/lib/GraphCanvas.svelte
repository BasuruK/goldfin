<script lang="ts">
  import { MarkerType, SvelteFlow, type Edge, type Node } from '@xyflow/svelte';
  import '@xyflow/svelte/dist/base.css';
  import GraphNodeCard from './GraphNodeCard.svelte';
  import {
    badgeForProvider,
    graphEdges,
    resolvePositions,
    type GraphNode,
    type GraphNodeCardData,
    type GraphNodeOutcome
  } from './graph-model.ts';

  let {
    nodes,
    providerType,
    selectedId = null,
    outcomes = {},
    sinkIds = {},
    onselect,
    editable = false,
    label = 'Workflow graph'
  }: {
    nodes: GraphNode[];
    providerType: (connectorId: string) => string | undefined;
    selectedId?: string | null;
    outcomes?: Record<string, GraphNodeOutcome>;
    sinkIds?: Record<string, true>;
    onselect?: (id: string) => void;
    editable?: boolean;
    label?: string;
  } = $props();

  const nodeTypes = { graph: GraphNodeCard };

  type CanvasNode = Node<GraphNodeCardData, 'graph'>;

  function badgeFor(connectorId: string): string {
    const provider = providerType(connectorId);
    if (!provider) return 'No Connector';
    return badgeForProvider(provider);
  }

  function nodeLabel(node: GraphNode): string {
    const name = node.name.trim() || 'Unnamed';
    const sink = sinkIds[node.id] ? ', output' : '';
    const status = outcomes[node.id]?.text;
    return `${name}, ${badgeFor(node.connectorId)} node${sink}${status ? `, ${status}` : ''}`;
  }

  const flowNodes = $derived.by<CanvasNode[]>(() => {
    const positions = resolvePositions(nodes);
    return nodes.flatMap(node => {
      const position = positions[node.id];
      if (!position) return [];
      return [
        {
          id: node.id,
          type: 'graph' as const,
          position,
          data: {
            nodeId: node.id,
            name: node.name.trim() || 'Unnamed',
            badge: badgeFor(node.connectorId),
            sink: Boolean(sinkIds[node.id]),
            selected: selectedId === node.id,
            outcome: outcomes[node.id] ?? null,
            label: nodeLabel(node),
            onselect: (nodeId: string) => onselect?.(nodeId)
          }
        }
      ];
    });
  });

  const flowEdges = $derived<Edge[]>(
    graphEdges(nodes).map(edge => ({
      ...edge,
      markerEnd: { type: MarkerType.ArrowClosed },
      style: 'stroke: var(--ufg3); stroke-width: 1.25;'
    }))
  );
</script>

{#if nodes.length === 0}
  <p class="graph-empty">Add a node to start the Workflow.</p>
{:else}
  <div class="graph-canvas" class:editable role="group" aria-label={label}>
    <!-- A read-only canvas re-fits whenever the node set changes, so every node stays in view. -->
    {#key editable ? 'editable' : nodes.map(node => node.id).join(',')}
      <SvelteFlow
        nodes={flowNodes}
        edges={flowEdges}
        {nodeTypes}
        fitView
        fitViewOptions={{ padding: 0.2 }}
        nodesDraggable={editable}
        nodesConnectable={editable}
        elementsSelectable={editable}
        deleteKey={editable ? 'Backspace' : null}
        zoomOnScroll={editable}
        zoomOnPinch={editable}
        zoomOnDoubleClick={editable}
        panOnDrag={editable}
        preventScrolling={editable}
      />
    {/key}
  </div>
{/if}

<style>
  .graph-empty {
    margin: 0;
    padding: 24px;
    text-align: center;
    color: var(--ufg3);
    font-size: 13px;
  }
  .graph-canvas {
    inline-size: 100%;
    block-size: 100%;
    min-block-size: 240px;
  }
  /* A read-only canvas keeps its handles measurable for edges but invisible. */
  .graph-canvas:not(.editable) :global(.svelte-flow__handle) {
    opacity: 0;
  }
  .graph-canvas :global(.svelte-flow__attribution) {
    font-size: 10px;
  }
</style>
