<script lang="ts">
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { onDestroy } from 'svelte';
  import PanelKnob from '#lib/PanelKnob.svelte';
  import PanelResize from '#lib/PanelResize.svelte';
  import GraphCanvas from '#lib/GraphCanvas.svelte';
  import GraphNodeEditor from '#lib/graphs/GraphNodeEditor.svelte';
  import NodePicker from '#lib/graphs/NodePicker.svelte';
  import {
    checkPaths,
    undoGraphEdit,
    connectGraphNodes,
    connectRefusalFor,
    disposeGraphEditor,
    disconnectGraphEdge,
    graphEditorSaveHeader,
    graphEditorSinkIds,
    graphEditorStore,
    graphSelectItems,
    loadGraphEditor,
    removeGraphNodes,
    selectGraphNode,
    setGraphName,
    setGraphNodePosition
  } from '#lib/graphs/editor-store.svelte.js';
  import { Button, Chip, Icon, Input, Select } from '$goldfin/lib/index.js';

  let panelWidth = $state(336);
  let collapsed = $state(false);
  let connectionHint = $state('');

  onDestroy(() => {
    disposeGraphEditor();
  });

  $effect(() => {
    const id = page.url.searchParams.get('id') ?? '';
    if (!id) {
      graphEditorStore.loadState = 'failed';
      graphEditorStore.loadError = 'This link does not name a Node Graph.';
      return;
    }
    if (id === graphEditorStore.workflowId && graphEditorStore.loadState === 'loaded') return;
    if (id === graphEditorStore.workflowId && graphEditorStore.loadState === 'loading') return;
    if (id === graphEditorStore.workflowId && graphEditorStore.loadState === 'failed') return;
    void loadGraphEditor(id);
  });

  const selectedNode = $derived(
    graphEditorStore.draft?.nodes.find((node) => node.id === graphEditorStore.selectedNodeId) ??
      null
  );

  const graphItems = $derived(graphSelectItems());
  const saveHeader = $derived(graphEditorSaveHeader());

  function connectorById(connectorId: string) {
    return graphEditorStore.connectors.find((connector) => connector.id === connectorId);
  }

  function datasetById(datasetId: string) {
    return graphEditorStore.datasets.find((dataset) => dataset.id === datasetId);
  }

  function chooseGraph(workflowId: string): void {
    if (!workflowId || workflowId === graphEditorStore.workflowId) return;
    void goto(`/graphs/editor/?id=${encodeURIComponent(workflowId)}`);
  }
</script>

<svelte:head>
  <title>Node Graph · Goldfin</title>
</svelte:head>

<div class="graph-editor-page workbench-page">
  <header class="graph-editor-bar">
    <h1 class="graph-editor-title">Node Graph</h1>
    {#if graphEditorStore.loadState === 'loaded' && graphItems.length > 0}
      <span class="graph-editor-sep" aria-hidden="true">/</span>
      <div class="graph-editor-saved">
        <Select
          type="single"
          label="Node Graph"
          items={graphItems}
          placeholder="Choose a Node Graph"
          bind:value={() => graphEditorStore.workflowId ?? '', chooseGraph}
          disabled={graphEditorStore.saving}
        />
      </div>
    {/if}
    {#if graphEditorStore.loadState === 'loaded' && saveHeader}
      <Chip role="status" aria-live="polite" tone={graphEditorStore.saveError ? 'warn' : 'muted'}>
        {saveHeader}
      </Chip>
    {/if}
    <span class="graph-editor-spacer"></span>
    <a class="graph-editor-back" href="/graphs/">Back to Node Graphs</a>
  </header>

  {#if graphEditorStore.loadState === 'loading' || graphEditorStore.loadState === 'idle'}
    <p class="note" role="status">Loading Node Graph…</p>
  {:else if graphEditorStore.loadState === 'failed'}
    <p class="note error" role="alert">{graphEditorStore.loadError}</p>
  {:else if graphEditorStore.draft}
    <div class="graph-editor-workbench" class:collapsed style:--requested-width={panelWidth + 'px'}>
      <section class="graph-editor-canvas" aria-label="Node Graph canvas">
        <div class="graph-editor-actions" role="group" aria-label="Graph actions">
          <Button type="button" disabled={!graphEditorStore.canUndo} onclick={undoGraphEdit}>
            <svg
              width="16"
              height="16"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <path d="M9 4 3 10l6 6M3 10h12a5 5 0 0 1 0 10h-3" />
            </svg>
            Undo
          </Button>
          <Button
            type="button"
            class="primary"
            disabled={!graphEditorStore.draft.nodes.length || graphEditorStore.checking}
            onclick={() => void checkPaths()}
          >
            <Icon name="check" />
            {graphEditorStore.checking ? 'Checking…' : 'Check paths'}
          </Button>
          <span role="status">{graphEditorStore.checkMessage}</span>
        </div>
        <GraphCanvas
          nodes={graphEditorStore.draft.nodes}
          {connectorById}
          {datasetById}
          selectedId={graphEditorStore.selectedNodeId}
          sinkIds={graphEditorSinkIds()}
          outcomes={graphEditorStore.checks}
          onselect={selectGraphNode}
          editable
          label="Node Graph editor"
          connectRefusal={connectRefusalFor}
          bind:connectionHint
          onposition={setGraphNodePosition}
          onconnect={connectGraphNodes}
          ondisconnect={disconnectGraphEdge}
          onremovenodes={removeGraphNodes}
        />
        <NodePicker />
      </section>
      <aside id="node-settings" class="graph-editor-side" aria-label="Node settings">
        <Input
          class="graph-side-name"
          label="Node Graph name"
          maxlength={80}
          required
          bind:value={() => graphEditorStore.draft?.name ?? '', setGraphName}
          disabled={graphEditorStore.saving}
        />
        {#if selectedNode}
          <GraphNodeEditor node={selectedNode} />
        {:else if graphEditorStore.draft.nodes.length > 0}
          <p class="note">Select a node on the canvas.</p>
        {/if}
      </aside>
      {#if !collapsed}
        <PanelResize
          label="Resize Node settings"
          controls="node-settings"
          bind:width={panelWidth}
          min={290}
          end
        />
      {/if}
      <PanelKnob
        class="graph-knob"
        side="end"
        controls="node-settings"
        expanded={!collapsed}
        label={collapsed ? 'Show Node settings' : 'Hide Node settings'}
        onclick={() => {
          collapsed = !collapsed;
        }}
      />
    </div>
  {/if}
</div>

<style>
  .graph-editor-page {
    display: grid;
    grid-template-rows: auto minmax(0, 1fr);
    block-size: calc(100dvh - var(--h-topbar));
    container-type: inline-size;
    overflow: clip;
    inline-size: 100%;
  }
  .graph-editor-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 12px;
    padding: 10px 16px;
    background: var(--uhead);
    border-block-end: 1px solid var(--uline);
    box-shadow: var(--uheadshadow);
    min-block-size: 52px;
  }
  .graph-editor-title {
    margin: 0;
    font: 600 18px/1 var(--font-ui);
    color: var(--ufg);
    letter-spacing: -0.01em;
  }
  .graph-editor-sep {
    font: 300 18px var(--font-ui);
    color: var(--ufg3);
  }
  .graph-editor-saved {
    min-inline-size: min(220px, 42vw);
  }
  .graph-editor-bar :global(.label) {
    position: absolute;
    inline-size: 1px;
    block-size: 1px;
    padding: 0;
    margin: -1px;
    overflow: hidden;
    clip: rect(0, 0, 0, 0);
    white-space: nowrap;
    border: 0;
  }
  .graph-editor-spacer {
    flex: 1;
  }
  .graph-editor-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    padding: 8px 16px;
    background: var(--uhead);
    border-block-end: 1px solid var(--uline);
    z-index: 1;
    overflow-wrap: anywhere;
  }
  .graph-editor-actions [role='status'] {
    color: var(--ufg2);
    font-size: 12px;
  }
  .graph-editor-back {
    font: 500 13px var(--font-ui);
    color: var(--ufg2);
    text-decoration: none;
  }
  .graph-editor-back:hover {
    color: var(--ufg);
    text-decoration: underline;
  }
  .graph-editor-page > .note {
    padding: 16px;
  }
  .graph-editor-workbench {
    display: grid;
    position: relative;
    --panel-size: min(var(--requested-width), 100cqi - 360px);
    grid-template-columns: minmax(0, 1fr) var(--panel-size);
    min-block-size: 0;
  }
  .graph-editor-canvas {
    position: relative;
    display: flex;
    flex-direction: column;
    min-block-size: 0;
    min-inline-size: 0;
    overflow: hidden;
    background: var(--uprompt);
  }
  .graph-editor-canvas :global(.graph-canvas) {
    flex: 1 1 auto;
    min-block-size: 0;
  }
  .graph-editor-side {
    display: flex;
    flex-direction: column;
    gap: 16px;
    min-block-size: 0;
    min-inline-size: 0;
    overflow-y: auto;
    overscroll-behavior: contain;
    padding: 12px 16px 16px;
    background: var(--uprompt);
    border-inline-start: 1px solid var(--uline);
  }
  .graph-editor-side :global(.graph-side-name.field) {
    margin: 0;
  }
  .graph-editor-workbench :global(.graph-knob) {
    position: absolute;
    inset-inline-end: var(--panel-size);
    inset-block-start: 50%;
    translate: 50% -50%;
    z-index: 3;
  }
  @container (width > 900px) {
    .collapsed {
      grid-template-columns: minmax(0, 1fr) 20px;
      background: var(--uhead);
    }
    .collapsed .graph-editor-side {
      visibility: hidden;
      padding: 0;
    }
    .collapsed :global(.graph-knob) {
      inset-inline-end: 10px;
      block-size: 32px;
    }
  }
  @container (max-width: 900px) {
    .graph-editor-workbench :global(.graph-knob),
    .graph-editor-workbench :global(.panel-resize) {
      display: none;
    }
    .graph-editor-workbench {
      grid-template-columns: 1fr;
      grid-template-rows: minmax(260px, 44dvh) minmax(0, 1fr);
    }
    .graph-editor-side {
      border-inline-start: 0;
      border-block-start: 1px solid var(--uline);
    }
  }
</style>
