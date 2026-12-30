<script lang="ts">
  import type { ConnectorWithKind } from './connector-kind.ts';
  import {
    Controls,
    ConnectionMode,
    ConnectionLineType,
    Position,
    SvelteFlow,
    type Connection,
    type Edge,
    type Node,
    type NodeChangeset
  } from '@xyflow/svelte';
  import '@xyflow/svelte/dist/base.css';
  import { untrack } from 'svelte';
  import FitGraph from './FitGraph.svelte';
  import GraphEdgeView from './GraphEdgeView.svelte';
  import { isSide, type Ports } from './graph-model.ts';
  import GraphNodeCard from './GraphNodeCard.svelte';
  import {
    GRAPH_NODE_HEIGHT,
    GRAPH_NODE_WIDTH,
    badgeForConnector,
    operationLabel,
    graphEdges,
    seedMissingPositions,
    type GraphNode,
    type GraphNodeCardData,
    type GraphNodeOutcome,
    type GraphPosition
  } from './graph-model.ts';

  let {
    nodes,
    connectorById,
    datasetById,
    selectedId = null,
    outcomes = {},
    sinkIds = {},
    onselect,
    onstatus,
    onchoosefile,
    editable = false,
    label = 'Workflow graph',
    connectRefusal,
    onposition,
    onconnect,
    ondisconnect,
    onremovenodes,
    connectionHint = $bindable('')
  }: {
    nodes: GraphNode[];
    connectorById: (connectorId: string) => ConnectorWithKind | undefined;
    datasetById?: (datasetId: string) => { name: string; documentCount: number } | undefined;
    selectedId?: string | null;
    outcomes?: Record<string, GraphNodeOutcome>;
    sinkIds?: Record<string, true>;
    onselect?: (id: string) => void;
    onstatus?: (id: string) => void;
    onchoosefile?: () => void;
    editable?: boolean;
    label?: string;
    connectRefusal?: (sourceId: string, targetId: string) => string | null;
    onposition?: (nodeId: string, position: GraphPosition, byKey: boolean) => void;
    onconnect?: (sourceId: string, targetId: string, ports: Ports) => void;
    ondisconnect?: (sourceId: string, targetId: string) => void;
    onremovenodes?: (nodeIds: string[]) => void;
    connectionHint?: string;
  } = $props();

  const nodeTypes = { graph: GraphNodeCard };

  const edgeTypes = { wire: GraphEdgeView };

  type CanvasNode = Node<GraphNodeCardData, 'graph'>;

  // The node a clicked or pressed port is on; Svelte Flow waits there for the second port.
  let pendingFrom = $state<string | null>(null);

  function startClickConnect(_event: unknown, { nodeId }: { nodeId: string | null }): void {
    connectionHint = '';
    pendingFrom = nodes.find((node) => node.id === nodeId)?.name.trim() || 'Unnamed';
  }

  function endClickConnect(): void {
    pendingFrom = null;
  }

  // Rebuilt nodes drop Svelte Flow's selection, which the arrow and delete keys act on.
  let pickedId = $state<string | null>(null);

  // A pick ends when the panel moves on, which Undo, add and remove do without a canvas event.
  $effect.pre(() => {
    const shown = selectedId;
    if (untrack(() => pickedId) !== shown) pickedId = null;
  });

  function badgeFor(node: GraphNode): string {
    const operation = operationLabel(node);
    if (operation) return operation;
    const connectorId = node.connectorId;
    const connector = connectorById(connectorId);
    if (!connector) return 'No Connector';
    return badgeForConnector(connector);
  }

  function datasetFor(node: GraphNode): GraphNodeCardData['dataset'] {
    const dataset = node.datasetId ? datasetById?.(node.datasetId) : undefined;
    if (!dataset) return undefined;
    const { name, documentCount } = dataset;
    return { name, count: `${documentCount} ${documentCount === 1 ? 'Document' : 'Documents'}` };
  }

  function nodeLabel(node: GraphNode): string {
    const name = node.name.trim() || 'Unnamed';
    const sink = sinkIds[node.id] ? ', output' : '';
    const dataset = datasetFor(node);
    const source = dataset ? `, ${dataset.name} · ${dataset.count}` : '';
    const status = outcomes[node.id]?.text;
    return `${name}, ${badgeFor(node)} node${sink}${source}${status ? `, ${status}` : ''}`;
  }

  const flowNodes = $derived.by<CanvasNode[]>(() => {
    const placed = seedMissingPositions(nodes);
    return placed.flatMap((node) => {
      const position = node.position;
      if (!position) return [];
      return [
        {
          id: node.id,
          type: 'graph' as const,
          position,
          selected: pickedId === node.id && selectedId === node.id,
          width: GRAPH_NODE_WIDTH,
          height: GRAPH_NODE_HEIGHT,
          sourcePosition: Position.Bottom,
          targetPosition: Position.Top,
          data: {
            onstatus,
            onchoosefile: node.operation === 'file' ? onchoosefile : undefined,
            nodeId: node.id,
            name: node.name.trim() || 'Unnamed',
            badge: badgeFor(node),
            detail:
              node.operation === 'display'
                ? node.inactive
                  ? 'Off'
                  : 'On'
                : (node.format ?? '').toUpperCase(),
            dataset: datasetFor(node),
            remove: editable ? () => onremovenodes?.([node.id]) : undefined,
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

  const flowEdges = $derived.by<Edge[]>(() => {
    const byId = new Map(nodes.map((node) => [node.id, node]));
    return graphEdges(nodes).map((edge) => {
      const ports = byId.get(edge.target)?.ports?.[edge.source];
      return {
        ...edge,
        type: 'wire',
        sourceHandle: ports?.source ?? 'bottom',
        targetHandle: ports?.target ?? 'top',
        data: {
          label: byId.get(edge.source)?.name + ' → ' + byId.get(edge.target)?.name,
          remove: editable ? () => ondisconnect?.(edge.source, edge.target) : undefined
        }
      };
    });
  });

  const fitViewKey = $derived(JSON.stringify(nodes.map((node) => node.id)));

  type FlowConnection = Connection | Edge;

  const isValidConnection = (connection: FlowConnection): boolean => {
    if (!editable || !connectRefusal) return true;
    const source = connection.source;
    const target = connection.target;
    const reason = connectRefusal(source, target);
    connectionHint = reason ?? '';
    return !reason;
  };

  function handleConnect(connection: Connection): void {
    const source = connection.source;
    const target = connection.target;
    if (!source || !target) return;
    connectionHint = '';
    if (!isSide(connection.sourceHandle) || !isSide(connection.targetHandle)) return;
    onconnect?.(source, target, {
      source: connection.sourceHandle,
      target: connection.targetHandle
    });
  }

  // The node under the pointer; an arrow key moves a node without ever dragging it.
  let draggedId: string | null = null;

  /** A finished drag and an arrow key both arrive here; a drag stop alone misses the keys. */
  function handleMove(id: string, dragging: boolean, position?: GraphPosition): void {
    if (dragging) {
      draggedId = id;
    } else if (position) {
      // A drag selects a node the panel may not show; that pick ends with the drag.
      if (pickedId !== selectedId) pickedId = null;
      onposition?.(id, position, draggedId !== id);
      draggedId = null;
    }
  }

  function handleNodeChanges(changes: NodeChangeset): void {
    for (const change of changes) {
      if (change.type === 'select' && change.selected) pickedId = change.id;
      else if (change.type === 'select' && pickedId === change.id) pickedId = null;
      else if (change.type === 'position')
        handleMove(change.id, Boolean(change.dragging), change.position);
    }
  }

  // Svelte Flow selects a node frame on Enter or Space; the panel follows, so the pick holds.
  function showFrameNode({ key, target }: KeyboardEvent): void {
    if (!editable || (key !== 'Enter' && key !== ' ') || !(target instanceof HTMLElement)) return;
    if (target.matches('.svelte-flow__node')) onselect?.(target.dataset.id ?? '');
  }

  // Svelte Flow hears the delete key on window; a press elsewhere on the page deletes nothing.
  function deleteFromCanvas(): Promise<boolean> {
    return Promise.resolve(Boolean(document.activeElement?.closest('.graph-canvas')));
  }

  function handleDelete({
    nodes: removedNodes,
    edges: removedEdges
  }: {
    nodes: Node[];
    edges: Edge[];
  }): void {
    const ids = removedNodes.map((node) => node.id).filter((id) => id !== '');
    for (const edge of removedEdges) {
      if (ids.includes(edge.source) || ids.includes(edge.target)) continue;
      if (edge.source && edge.target) ondisconnect?.(edge.source, edge.target);
    }
    if (ids.length > 0) onremovenodes?.(ids);
  }
</script>

{#if nodes.length === 0}
  <p class="graph-empty">
    {editable ? 'Add a node to start the Node Graph.' : 'This graph has no nodes yet.'}
  </p>
{:else}
  <div class="graph-canvas" class:editable role="group" aria-label={label}>
    {#if editable && (connectionHint || pendingFrom !== null)}
      <div class="graph-connect-hint" role="status">
        {#if connectionHint}<span>{connectionHint}</span>{/if}
        {#if pendingFrom !== null}
          <span class="pending">Connecting from {pendingFrom}. Choose a port on another node.</span>
        {/if}
      </div>
    {/if}
    {#key fitViewKey}
      <SvelteFlow
        nodes={flowNodes}
        edges={flowEdges}
        {nodeTypes}
        {edgeTypes}
        connectionMode={ConnectionMode.Loose}
        connectionLineType={ConnectionLineType.SmoothStep}
        minZoom={editable ? 0.25 : 0.01}
        maxZoom={1.6}
        fitView
        fitViewOptions={{ padding: 0.24, maxZoom: 1.1 }}
        nodesDraggable
        nodesConnectable={editable}
        elementsSelectable={editable}
        edgesFocusable={editable}
        deleteKey={editable ? 'Backspace' : null}
        zoomOnScroll
        zoomOnPinch
        zoomOnDoubleClick
        panOnDrag
        preventScrolling
        {isValidConnection}
        onbeforeconnect={handleConnect}
        onclickconnectstart={startClickConnect}
        onclickconnectend={endClickConnect}
        oninit={endClickConnect}
        onnodeschange={handleNodeChanges}
        onbeforedelete={deleteFromCanvas}
        onkeydown={showFrameNode}
        ondelete={editable ? handleDelete : undefined}
      >
        <Controls
          showLock={false}
          orientation="horizontal"
          buttonBgColor="var(--uhead)"
          buttonColor="var(--ufg)"
          buttonBorderColor="var(--uline)"
          buttonBgColorHover="var(--uhl)"
        />
        {#if !editable}
          <FitGraph />
        {/if}
      </SvelteFlow>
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
    position: relative;
    inline-size: 100%;
    block-size: 100%;
  }
  .graph-canvas.editable {
    min-block-size: 240px;
  }
  .graph-canvas :global(.svelte-flow) {
    background: radial-gradient(var(--uline) 1px, transparent 1px) 0 0 / 18px 18px;
    --xy-edge-stroke: var(--ufg3);
    --xy-edge-stroke-width: 1.5;
    --xy-edge-stroke-selected: var(--ufg2);
    --xy-connectionline-stroke: var(--ufg3);
  }
  /* tokens.css sets `svg { max-width: 100%; height: auto }`, which collapses
     Svelte Flow's SVGs inside the 0px .svelte-flow__edges box to width 0 so
     browsers skip painting edges and markers entirely. */
  .graph-canvas :global(.svelte-flow__edges svg),
  .graph-canvas :global(svg.svelte-flow__connectionline) {
    max-width: none;
    height: revert;
  }
  .graph-connect-hint {
    position: absolute;
    z-index: 2;
    inset-inline: 12px;
    inset-block-start: 8px;
    padding: 6px 10px;
    border-radius: 6px;
    background: var(--uhead);
    border: 1px solid var(--uline);
    font: 500 12px var(--font-ui);
    color: var(--warn);
    pointer-events: none;
  }
  .graph-connect-hint span {
    display: block;
  }
  .graph-connect-hint .pending {
    color: var(--ufg2);
  }
  /* A read-only canvas keeps its handles measurable for edges but invisible. */
  .graph-canvas:not(.editable) :global(.svelte-flow__handle) {
    opacity: 0;
  }
  .graph-canvas :global(.svelte-flow__attribution) {
    font-size: 10px;
  }
</style>
