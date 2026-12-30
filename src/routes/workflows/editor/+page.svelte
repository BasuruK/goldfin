<script lang="ts">
  import { Dialog } from 'bits-ui';
  import PanelResize from '#lib/PanelResize.svelte';
  import ProbeTimeline from '#lib/workflows/ProbeTimeline.svelte';
  import DisplayResult from '#lib/workflows/DisplayResult.svelte';
  import ProbeWaterfall from '#lib/workflows/ProbeWaterfall.svelte';
  import PanelKnob from '#lib/PanelKnob.svelte';
  import { page } from '$app/state';
  import { onDestroy, onMount } from 'svelte';
  import {
    Button,
    DialogBody,
    DialogHeader,
    Chip,
    CopyButton,
    FieldGroup,
    FileDrop,
    Icon,
    Input,
    JSONViewer,
    LoadingStatus,
    Pill,
    ReadRow,
    RunButton,
    SegmentedControl,
    Skeleton,
    Tabs
  } from '$goldfin/lib/index.js';
  import MarkdownField from '#lib/MarkdownField.svelte';
  import { DOCUMENT_ACCEPT, MAX_DOCUMENT_BYTES, validateDocument } from '#lib/ocr/documents.js';
  import GraphCanvas from '#lib/GraphCanvas.svelte';
  import { isDocumentSource } from '#lib/graph-connection.ts';
  import { operationLabel, seedMissingPositions, type GraphPosition } from '#lib/graph-model.ts';
  import DatasetSource from '#lib/workflows/DatasetSource.svelte';
  import {
    badgeForConnector,
    connectorShowsModels,
    nodeKindForConnector,
    type WorkflowNodeDraft,
    type WorkflowProbeNode
  } from '#lib/workflows/api.ts';
  import { layeredLayout } from '#lib/workflows/graph.ts';
  import { validateWorkflowGraph } from '#lib/workflows/graph.ts';
  import {
    chooseDocument,
    disposeWorkflowsPage,
    loadWorkflowPage,
    nodeLabel,
    probeStale,
    runProbe,
    selectNode,
    setModelPrice,
    stopWorkflowProbe,
    workflowStore
  } from '#lib/workflows/store.svelte.js';
  import {
    estimateCost,
    formatCost,
    formatDuration,
    formatFinishedAt,
    formatTokens,
    nodeOutcome,
    nullLineIndexesFromValue,
    parseOutput,
    pricingKey,
    probeSummary,
    saveAndRunPlan,
    stopReasonLabel,
    type NodeOutcomeTone
  } from '#lib/workflows/probe-view.ts';

  const probeKey = 'goldfin.workflows.probe';
  let pageEl: HTMLDivElement;
  let panelWidth = $state(300);
  let timeline = $state(false);
  let probeOpen = $state(false);
  let animateProbe = $state(false);
  let statusId = $state<string | null>(null);
  let height = $state(0);
  let drawerSize = $state(0);
  // Keep drawer rearrangements out of the saved graph and Probe fingerprint.
  let drawerNodes = $derived(seedMissingPositions(workflowStore.draft?.nodes ?? []));
  // Reserve 200px for Results and the grip, or half of a short viewport.
  const maxSize = $derived(height - Math.min(200, Math.ceil(height / 2)));
  const drawerHeight = $derived(Math.min(drawerSize, maxSize));
  let dragStart = 0;
  let startSize = 0;
  let dragged = false;

  function startDrag(event: PointerEvent & { currentTarget: HTMLElement }) {
    if (event.button !== 0 || !event.isPrimary) return;
    dragStart = event.clientY;
    startSize = drawerHeight;
    dragged = false;
    event.currentTarget.setPointerCapture(event.pointerId);
  }

  function dragDrawer(event: PointerEvent & { currentTarget: HTMLElement }) {
    if (!event.currentTarget.hasPointerCapture(event.pointerId)) return;
    const delta = dragStart - event.clientY;
    if (Math.abs(delta) < 4 && !dragged) return;
    dragged = true;
    drawerSize = Math.min(maxSize, Math.max(0, startSize + delta));
  }

  function resizeKey(event: KeyboardEvent) {
    switch (event.key) {
      case 'ArrowUp':
        drawerSize = Math.min(maxSize, drawerHeight + 48);
        break;
      case 'ArrowDown':
        drawerSize = Math.max(0, drawerHeight - 48);
        break;
      case 'End':
        drawerSize = maxSize;
        break;
      case 'Home':
        drawerSize = 0;
        break;
      default:
        return;
    }
    event.preventDefault();
  }

  let runButton = $state<{ trigger: () => void } | null>(null);
  let jsonViewer = $state<{ collapseAll: () => void; expandAll: () => void } | null>(null);
  let nullJumpIndex = $state(-1);
  let tickNow = $state(0);
  let treeExpandedAll = $state(false);
  let elapsedTimer: ReturnType<typeof setInterval> | undefined;

  onMount(() => {
    probeOpen = pageEl.clientWidth >= 1100;
    try {
      const saved = localStorage.getItem(probeKey);
      if (saved !== null) probeOpen = saved === 'open';
    } catch {
      // Keep the responsive default when storage is unavailable.
    }
  });

  const workflowId = $derived(page.url.searchParams.get('id'));
  $effect(() => {
    void loadWorkflowPage(workflowId);
  });

  onDestroy(() => {
    disposeWorkflowsPage();
    if (elapsedTimer !== undefined) clearInterval(elapsedTimer);
  });

  $effect(() => {
    if (!workflowStore.probeBusy) {
      if (elapsedTimer !== undefined) {
        clearInterval(elapsedTimer);
        elapsedTimer = undefined;
      }
      return;
    }
    tickNow = performance.now();
    elapsedTimer = setInterval(() => {
      tickNow = performance.now();
    }, 100);
    return () => {
      if (elapsedTimer !== undefined) clearInterval(elapsedTimer);
      elapsedTimer = undefined;
    };
  });

  function connectorById(connectorId: string) {
    return workflowStore.connectors.find((connector) => connector.id === connectorId);
  }

  const fileNode = $derived(workflowStore.draft?.nodes.find((node) => node.operation === 'file'));
  // The node that feeds the Document in: a File node takes an upload, a Dataset node a stored one.
  const sourceNode = $derived(workflowStore.draft?.nodes.find(isDocumentSource));
  let fileDrop: { browse: () => void };
  // The Document the shown results came from; a restored Probe has its name and size but no file.
  const resultDocument = $derived.by(() => {
    const saved = workflowStore.savedProbe;
    if (saved) return { name: saved.documentName, size: saved.documentSize };
    return workflowStore.probeDocument;
  });
  const resultDocumentLabel = $derived(
    resultDocument ? `${resultDocument.name} · ${(resultDocument.size / 1024).toFixed(1)} KB` : ''
  );
  const documentValidation = $derived.by(() => {
    const file = workflowStore.probeDocument;
    if (!(file instanceof File)) return null;
    if (!fileNode) return validateDocument(file);
    if (!file.size) return 'Choose a file that is not empty.';
    return file.size > MAX_DOCUMENT_BYTES ? 'Choose a file up to 30 MB.' : null;
  });

  function browseDocument() {
    probeOpen = true;
    fileDrop.browse();
  }

  const graphValidation = $derived.by(() => {
    const draft = workflowStore.draft;
    if (!draft) return null;
    if (draft.nodes.length === 0) return 'Add a node before running a Probe.';
    const v = validateWorkflowGraph(draft.name, draft.nodes, connectorById);
    return v.kind === 'invalid' ? v.message : null;
  });

  const runPlan = $derived(
    saveAndRunPlan({
      workflowDirty: false,
      promptDirtyIds: [],
      documentMissing: !workflowStore.probeDocument,
      documentInvalid: documentValidation,
      graphInvalid: graphValidation,
      workflowUnsaved: !workflowStore.draft?.workflowId
    })
  );

  const runDisabled = $derived(runPlan.blocked !== null);

  const elapsedMs = $derived.by(() => {
    void tickNow;
    const start = workflowStore.probeStartedAt;
    if (!workflowStore.probeBusy || start === null) return 0;
    return Math.max(0, performance.now() - start);
  });

  const statusChip = $derived.by(() => {
    if (workflowStore.probeBusy) {
      return { tone: 'running' as const, text: `Running · ${formatDuration(elapsedMs)}` };
    }
    if (workflowStore.probeError) return { tone: 'error' as const, text: 'Probe failed' };
    const nodes = workflowStore.probeResult?.nodes ?? [];
    if (nodes.length === 0) return { tone: 'stopped' as const, text: 'Ready' };
    const summary = probeSummary(nodes, workflowStore.pricing, nodePriceKeys(), llmNodeCount());
    if (summary.chip === 'error') return { tone: 'error' as const, text: 'Probe failed' };
    if (summary.chip === 'running') return { tone: 'running' as const, text: 'Stopped early' };
    return { tone: 'ok' as const, text: 'Probe finished' };
  });

  const displays = $derived(
    (workflowStore.draft?.nodes ?? [])
      .filter((node) => node.operation === 'display')
      .sort((a, b) => (a.displayId ?? 0) - (b.displayId ?? 0))
  );
  const activeDisplays = $derived(displays.filter((node) => !node.inactive));

  const selectedNode = $derived(
    workflowStore.draft?.nodes.find((node) => node.id === workflowStore.selectedNodeId) ?? null
  );

  const probeByNodeId = $derived(
    Object.fromEntries((workflowStore.probeResult?.nodes ?? []).map((item) => [item.nodeId, item]))
  );

  const executionIds = $derived.by(() => {
    const draft = workflowStore.draft;
    if (!draft) return [];
    return layeredLayout(draft.nodes).flatMap((layer) => layer);
  });

  const failedNode = $derived(
    workflowStore.probeResult?.nodes.find((item) => item.status === 'failed')
  );
  const statusNode = $derived(workflowStore.draft?.nodes.find((node) => node.id === statusId));
  const statusItem = $derived(statusId ? probeByNodeId[statusId] : undefined);

  const stale = $derived(probeStale());

  const dagOutcomes = $derived.by(() => {
    const outcomes: Record<string, { tone: NodeOutcomeTone; text: string }> = {};
    for (let i = 0; i < executionIds.length; i++) {
      const id = executionIds[i];
      if (!id) continue;
      const item = probeByNodeId[id];
      if (item) {
        const base = nodeOutcome(item);
        if (base) outcomes[id] = base;
      } else if (failedNode && id !== sourceNode?.id) {
        outcomes[id] = { tone: 'muted', text: 'Not reached' };
      }
    }
    if (sourceNode && resultDocument) {
      outcomes[sourceNode.id] = { tone: 'muted', text: resultDocument.name };
    }
    return outcomes;
  });

  const selectedProbe = $derived(
    workflowStore.selectedNodeId ? probeByNodeId[workflowStore.selectedNodeId] : undefined
  );

  const selectedParse = $derived.by(() => {
    const text = selectedProbe?.text ?? '';
    if (!text) return null;
    return parseOutput(text);
  });

  const nullLines = $derived(
    selectedParse?.kind === 'json' ? nullLineIndexesFromValue(selectedParse.value) : []
  );

  const activeNullLine = $derived(
    nullJumpIndex >= 0 && nullLines.length > 0
      ? (nullLines[nullJumpIndex % nullLines.length] ?? null)
      : null
  );

  $effect(() => {
    void workflowStore.selectedNodeId;
    void workflowStore.probeResult;
    nullJumpIndex = -1;
    treeExpandedAll = false;
  });

  function nodePriceKeys(): Record<string, string> {
    const keys: Record<string, string> = {};
    for (const node of workflowStore.draft?.nodes ?? []) {
      const connector = connectorById(node.connectorId);
      if (nodeKindForConnector(connector) !== 'llm') continue;
      if (!node.connectorId || !node.modelId) continue;
      keys[node.id] = pricingKey(node.connectorId, node.modelId);
    }
    return keys;
  }

  const priceKeysRecord = $derived(nodePriceKeys());

  function llmNodeCount(): number {
    return Object.keys(priceKeysRecord).length;
  }

  const distinctPriceKeys = $derived([...new Set(Object.values(priceKeysRecord))]);

  const waterfallNodes = $derived.by(() => {
    const draft = workflowStore.draft;
    if (!draft) return [];
    return executionIds
      .map((id) => draft.nodes.find((node) => node.id === id))
      .filter((node): node is NonNullable<typeof node> => Boolean(node))
      .map((node) => {
        const connector = connectorById(node.connectorId);
        const kind = node.operation ?? (nodeKindForConnector(connector) === 'llm' ? 'llm' : 'ocr');
        return { id: node.id, name: node.name.trim() || node.id, kind };
      });
  });

  const lastProbeSummary = $derived.by(() => {
    const nodes = workflowStore.probeResult?.nodes ?? [];
    return probeSummary(nodes, workflowStore.pricing, priceKeysRecord, llmNodeCount());
  });

  const wallLabel = $derived(
    workflowStore.probeWallMs !== null ? formatDuration(workflowStore.probeWallMs) : '—'
  );

  const finishedClock = $derived(
    workflowStore.probeFinishedAt
      ? // shortcut: a page left open past midnight keeps the time-only label; add a timer if that matters.
        formatFinishedAt(workflowStore.probeFinishedAt, Date.now())
      : ''
  );

  // The narrow header may wrap between the finish time and the total, never inside either.
  const lastProbeAside = $derived(
    [finishedClock, wallLabel].map((part) => part.replaceAll(' ', '\u00a0')).join('\u00a0· ')
  );

  function costFor(node: WorkflowProbeNode): number | null {
    const key = priceKeysRecord[node.nodeId];
    return key ? estimateCost(node.usage, workflowStore.pricing[key]) : null;
  }

  const selectedNodeCost = $derived(selectedProbe ? costFor(selectedProbe) : null);

  const hasNodePrices = $derived.by(() => {
    const key = workflowStore.selectedNodeId
      ? priceKeysRecord[workflowStore.selectedNodeId]
      : undefined;
    if (!key) return false;
    const price = workflowStore.pricing[key];
    if (!price) return false;
    return price.input !== null && price.output !== null && price.input >= 0 && price.output >= 0;
  });

  const copyLabel = $derived.by(() => {
    if (workflowStore.resultTab === 'input') return 'Copy input';
    if (workflowStore.outputView === 'text') return 'Copy text';
    return 'Copy JSON';
  });

  const copyText = $derived.by(() => {
    if (workflowStore.resultTab === 'input') return inputCopyText();
    return selectedProbe?.text ?? '';
  });

  function inputCopyText(): string {
    const node = selectedNode;
    if (!node) return '';
    const connector = connectorById(node.connectorId);
    const kind = nodeKindForConnector(connector);
    if (kind !== 'llm') return resultDocumentLabel;
    return node.inputNodeIds
      .map((fromId) => {
        const name = nodeLabel(fromId);
        const text =
          (fromId === sourceNode?.id ? resultDocument?.name : probeByNodeId[fromId]?.text) ?? '';
        return `## ${name}\n\n${text}`;
      })
      .join('\n\n');
  }

  function llmRunsLabel(node: WorkflowNodeDraft): string {
    const prompt = workflowStore.prompts.find((p) => p.id === node.promptId);
    const ver = prompt?.latestVersion?.version;
    if (ver === undefined) return '· no Prompt';
    return `· Prompt v${ver}`;
  }

  function whatRunsValue(node: WorkflowNodeDraft): string {
    if (node.operation === 'toon-json') return 'TOON → JSON';
    if (node.operation === 'display')
      return '#' + node.displayId + (node.inactive ? ' · Inactive' : ' · Active');
    const connector = connectorById(node.connectorId);
    if (!connector) return 'Missing Connector';
    if (nodeKindForConnector(connector) === 'llm') {
      return (node.modelId || 'No model') + ' ' + llmRunsLabel(node);
    }
    return connectorShowsModels(connector.providerType) ? node.modelId || 'No model' : '';
  }

  function toggleProbePanel(event: MouseEvent): void {
    animateProbe = event.detail > 0;
    probeOpen = !probeOpen;
    try {
      localStorage.setItem(probeKey, probeOpen ? 'open' : 'closed');
    } catch {
      // The panel still works for this visit.
    }
  }

  function jumpNextNull(): void {
    if (nullLines.length === 0) return;
    nullJumpIndex = nullJumpIndex < 0 ? 0 : (nullJumpIndex + 1) % nullLines.length;
  }

  const nullJumpAriaLabel = $derived.by(() => {
    if (nullLines.length === 0) return '';
    const line = activeNullLine;
    if (line === null) return `${nullLines.length} null values. Jump to next`;
    return `${nullLines.length} null values. Jump to next, line ${line + 1}`;
  });

  function toggleTreeFold(): void {
    if (!jsonViewer) return;
    if (treeExpandedAll) {
      jsonViewer.collapseAll();
      treeExpandedAll = false;
    } else {
      jsonViewer.expandAll();
      treeExpandedAll = true;
    }
  }

  function handleKeydown(event: KeyboardEvent): void {
    if (!(event.metaKey || event.ctrlKey) || event.key !== 'Enter') return;
    if (document.querySelector('[role="dialog"], [role="alertdialog"]')) return;
    event.preventDefault();
    runButton?.trigger();
  }

  function costFootnote(): string {
    const s = lastProbeSummary;
    if (s.totalCost !== null) {
      if (s.pricedCount < s.llmCount && s.llmCount > 0) {
        return `${formatCost(s.totalCost)} (${s.pricedCount} of ${s.llmCount} LLM nodes priced)`;
      }
      return formatCost(s.totalCost);
    }
    return s.llmCount > 0 ? 'Set pricing to estimate' : '—';
  }

  const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/i.test(navigator.platform);

  const notReachedFailed = $derived(selectedNode && !selectedProbe ? failedNode?.nodeName : null);

  function parsePillTitle(): string {
    const p = selectedParse;
    if (!p || p.kind === 'json') return '';
    if (p.reason === 'fenced') return p.detail ?? 'wrapped in a Markdown code fence';
    if (p.reason === 'empty') return 'empty';
    return p.detail ?? 'not JSON';
  }

  function pricingError(key: string, field: 'input' | 'output'): string {
    const row = workflowStore.pricing[key];
    if (!row) return '';
    const value = field === 'input' ? row.input : row.output;
    if (value === null) return '';
    if (!Number.isFinite(value) || value < 0) return 'Enter 0 or more.';
    return '';
  }

  function clearPricing(key: string): void {
    setModelPrice(key, 'input', '');
    setModelPrice(key, 'output', '');
  }
</script>

{#snippet documentPicker()}
  <FileDrop
    bind:this={fileDrop}
    bind:file={
      () => (workflowStore.probeDocument instanceof File ? workflowStore.probeDocument : null),
      chooseDocument
    }
    accept={fileNode ? '' : DOCUMENT_ACCEPT}
    label={fileNode?.name ?? 'Document'}
    name={fileNode ? 'Choose a file' : 'Choose a Document'}
    description={fileNode ? 'Browse or drop one file · up to 30 MB' : undefined}
    disabled={workflowStore.probeBusy}
  />
  {#if documentValidation}
    <p class="note error" role="alert">{documentValidation}</p>
  {/if}
{/snippet}

{#snippet compactRun()}
  {#if !probeOpen}
    <Button
      type="button"
      size="small"
      variant="primary"
      disabled={runDisabled || workflowStore.probeBusy}
      aria-keyshortcuts="Meta+Enter Control+Enter"
      onclick={() => runButton?.trigger()}
    >
      <Icon name="play" size={13} />
      Run
    </Button>
  {/if}
{/snippet}

{#snippet notSavedNotice()}
  <!-- Always in the page, so screen readers announce the text when it arrives. -->
  <div class="wf-unsaved" role="status">
    <!-- An error hides the Displays, so there are no results for the notice to speak about. -->
    {#if workflowStore.probeResult?.saved === false && !workflowStore.probeBusy && !(displays.length && workflowStore.probeError)}
      <p class="note wf-unsaved-note">
        These results were not saved. They will be lost when you leave this page.
      </p>
    {/if}
  </div>
{/snippet}

{#snippet errorDetails(message: string, label = 'Error details')}
  <div class="wf-error" role="alert">
    <label>
      <span class="label">{label}</span>
      <textarea class="input" readonly rows="4" spellcheck={false} value={message}></textarea>
    </label>
  </div>
{/snippet}

{#if statusNode}
  <Dialog.Root
    open
    onOpenChange={(open) => {
      if (!open) statusId = null;
    }}
  >
    <Dialog.Portal>
      <Dialog.Overlay class="gf-overlay" />
      <Dialog.Content class="modal wf-status">
        <DialogHeader parts={Dialog} title="Execution status" description={statusNode.name} close />
        <DialogBody>
          {#if workflowStore.probeBusy}
            <p>Probe running. Node status is available when it finishes.</p>
          {:else if workflowStore.probeError}
            {@render errorDetails(workflowStore.probeError)}
          {:else if statusItem}
            <ReadRow value={formatDuration(statusItem.durationMs)}>
              {#if statusItem.status === 'failed'}
                <Chip tone="error">Failed</Chip>
              {:else if statusItem.status === 'incomplete'}
                <Chip tone="stopped">Incomplete</Chip>
              {:else}
                <Chip>Success</Chip>
              {/if}
            </ReadRow>
            {#if statusItem.stopReason}<p>{stopReasonLabel(statusItem.stopReason)}</p>{/if}
            {#if statusItem.status === 'failed'}
              {@render errorDetails(statusItem.error || 'This node failed.')}
            {:else if statusNode.inactive}
              <p>This Display is inactive.</p>
            {:else if statusItem.text}
              <header class="wf-output-subhead">
                <h3 class="wf-output-label">Raw output</h3>
                <span class="wf-col-spacer"></span>
                <CopyButton label="Copy node output" text={statusItem.text} />
              </header>
              <pre class="wf-raw">{statusItem.text}</pre>
            {:else}
              <p>No output for this node.</p>
            {/if}
            {#if stale}<p>Workflow changed since this Probe.</p>{/if}
          {:else if failedNode}
            <p>Not reached. The Probe stopped at {failedNode.nodeName}.</p>
          {:else}
            <p>No Probe yet.</p>
          {/if}
        </DialogBody>
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>
{/if}

<svelte:head>
  <title>Workflows · Goldfin</title>
</svelte:head>

<svelte:window onkeydown={handleKeydown} />

<div class="workflows-page workbench-page" bind:this={pageEl}>
  <header class="wf-bar workflows-toolbar">
    <a class="wf-title" href="/workflows/">Workflows</a>
    {#if workflowStore.draft}
      <span class="wf-sep" aria-hidden="true">/</span>
      <h1 class="wf-saved">{workflowStore.draft.name}</h1>
    {/if}
    <span class="wf-bar-spacer"></span>
    {#if workflowStore.listState === 'loaded' && workflowStore.draft}
      <Chip role="status" aria-live="polite" tone={statusChip.tone}>{statusChip.text}</Chip>
    {/if}
  </header>

  {#if workflowStore.listState === 'loading' || workflowStore.listState === 'idle'}
    <div class="wf-loading">
      <Skeleton rows={6} />
    </div>
  {:else if workflowStore.listState === 'failed'}
    <div class="wf-loading">
      <p class="note error" role="alert">{workflowStore.listError}</p>
      <Button type="button" onclick={() => loadWorkflowPage(workflowId)}>Retry</Button>
    </div>
  {:else if workflowStore.draft}
    <div
      class="wf-workbench"
      style:--requested-width={panelWidth + 'px'}
      class:animateProbe
      class:probe-closed={!probeOpen}
      bind:clientHeight={height}
    >
      <aside
        id="wf-probe-panel"
        class="wf-col wf-col-probe"
        inert={!probeOpen}
        aria-label="Probe panel"
      >
        <header class="wf-col-head">
          <h2 class="wf-col-title">Probe</h2>
        </header>
        <div class="wf-probe-body">
          {#if !sourceNode}
            {@render documentPicker()}
          {/if}

          <FieldGroup>
            {#each executionIds as nodeId (nodeId)}
              {@const node = workflowStore.draft?.nodes.find((n) => n.id === nodeId)}
              {#if node?.operation === 'file'}
                {@render documentPicker()}
              {:else if node?.operation === 'dataset'}
                {#key node.datasetId}
                  <DatasetSource label={node.name.trim() || node.id} datasetId={node.datasetId} />
                {/key}
              {:else if node}
                {@const detail = whatRunsValue(node)}
                <div class="wf-step">
                  <Pill>
                    {node.operation === 'display'
                      ? 'Display'
                      : node.operation === 'toon-json'
                        ? 'Convert'
                        : badgeForConnector(connectorById(node.connectorId))}
                  </Pill>
                  <div>
                    <strong>{node.name.trim() || node.id}</strong>
                    {#if detail}<div class="wf-meta">{detail}</div>{/if}
                  </div>
                </div>
              {/if}
            {:else}
              <p class="note">No nodes yet.</p>
            {/each}
          </FieldGroup>

          <FieldGroup label="Model pricing" aside="USD · this browser">
            {#each distinctPriceKeys as key (key)}
              {@const modelId = key.split(':').slice(1).join(':')}
              <p class="wf-price-caption mono">{modelId}</p>
              <div class="wf-price-grid">
                <Input
                  affix
                  type="number"
                  min="0"
                  step="0.01"
                  inputmode="decimal"
                  label="Input"
                  error={pricingError(key, 'input')}
                  bind:value={
                    () => String(workflowStore.pricing[key]?.input ?? ''),
                    (raw: string) => setModelPrice(key, 'input', raw)
                  }
                >
                  {#snippet prefix()}<span>$</span>{/snippet}
                  {#snippet suffix()}<span class="unit">/ 1M in</span>{/snippet}
                </Input>
                <Input
                  affix
                  type="number"
                  min="0"
                  step="0.01"
                  inputmode="decimal"
                  label="Output"
                  error={pricingError(key, 'output')}
                  bind:value={
                    () => String(workflowStore.pricing[key]?.output ?? ''),
                    (raw: string) => setModelPrice(key, 'output', raw)
                  }
                >
                  {#snippet prefix()}<span>$</span>{/snippet}
                  {#snippet suffix()}<span class="unit">/ 1M out</span>{/snippet}
                </Input>
              </div>
              {#if (workflowStore.pricing[key]?.input ?? null) !== null || (workflowStore.pricing[key]?.output ?? null) !== null}
                <Button type="button" variant="link" onclick={() => clearPricing(key)}>
                  Clear
                </Button>
              {/if}
            {/each}
          </FieldGroup>

          <FieldGroup
            label="Last Probe"
            aside={workflowStore.probeResult ? lastProbeAside : 'No Probe yet'}
          >
            {#if workflowStore.probeResult}
              <ProbeWaterfall
                nodes={waterfallNodes}
                probeNodes={workflowStore.probeResult.nodes}
                onselect={selectNode}
              />
              <div class="wf-legend">
                {#each workflowStore.probeResult.nodes as item (item.nodeId)}
                  <ReadRow label={item.nodeName} value={formatDuration(item.durationMs)}>
                    <span
                      class="wf-swatch"
                      data-kind={item.kind}
                      data-failed={item.status === 'failed'}
                    ></span>
                  </ReadRow>
                {/each}
              </div>
              <ReadRow label="Tokens in" value={formatTokens(lastProbeSummary.tokensIn)} />
              <ReadRow label="Tokens out" value={formatTokens(lastProbeSummary.tokensOut)} />
              <ReadRow label="Est. cost" value={costFootnote()} />
              <ReadRow label="Wall time" value={wallLabel} />
            {/if}
          </FieldGroup>
        </div>
        <footer class="wf-probe-foot">
          <RunButton
            bind:this={runButton}
            label={runPlan.label}
            ariaLabel={runPlan.label}
            keyshortcuts="Meta+Enter Control+Enter"
            probeElapsed={(elapsedMs / 1000).toFixed(1) + ' s'}
            runningText="Select the button again to stop."
            doneText={failedNode || workflowStore.probeError ? 'Probe failed.' : 'Probe finished.'}
            stoppedText="Probe stopped."
            disabled={workflowStore.probeBusy ? false : runDisabled}
            onRun={runProbe}
            onStop={stopWorkflowProbe}
          />
          <p class="field-desc wf-run-status" role="status">
            {#if runPlan.blocked}
              {runPlan.blocked}
            {:else if runPlan.status}
              {runPlan.status}
              <span class="kbd" aria-hidden="true">{isMac ? '⌘' : 'Ctrl'}↵</span>
            {/if}
          </p>
        </footer>
      </aside>

      {#if probeOpen}
        <PanelResize
          label="Resize Probe panel"
          controls="wf-probe-panel"
          bind:width={panelWidth}
          min={280}
        />
      {/if}
      <PanelKnob
        class="wf-knob"
        side="start"
        expanded={probeOpen}
        controls="wf-probe-panel"
        label={probeOpen ? 'Hide Probe panel' : 'Show Probe panel'}
        onclick={toggleProbePanel}
      />

      <section class="wf-col wf-col-result wf-result" aria-label="Result column">
        {#if displays.length}
          <header class="wf-col-head">
            <h2 class="wf-col-title">Results</h2>
            <span class="wf-col-spacer"></span>{@render compactRun()}
          </header>
          {@render notSavedNotice()}
          <div class="display-results">
            {#if !activeDisplays.length}
              <p class="note">No active Displays. Enable one in Node Graphs.</p>
            {:else if workflowStore.probeBusy}
              <LoadingStatus text="Running Probe…" />
            {:else if workflowStore.probeError}
              {@render errorDetails(workflowStore.probeError)}
            {:else if !workflowStore.probeResult}
              <p class="note">Run a Probe to see the active Displays.</p>
            {:else}
              {#if stale}<Pill>Workflow changed since this Probe</Pill>{/if}
              {#each workflowStore.probeResult.nodes.filter((item) => item.status === 'failed') as failure (failure.nodeId)}
                {@render errorDetails(
                  failure.error || 'This node failed.',
                  failure.nodeName + ' · Error details'
                )}
              {/each}
              {#each activeDisplays as display (display.id)}
                <DisplayResult {display} item={probeByNodeId[display.id]} />
              {/each}
            {/if}
          </div>
        {:else}
          <header class="wf-col-head">
            <h2 class="wf-col-title">Result</h2>
            {#if selectedNode}
              <span class="wf-node-name">{selectedNode.name.trim() || selectedNode.id}</span>
            {/if}
            {#if selectedParse}
              {#if selectedParse.kind === 'json'}
                <Pill class="ok-pill">Parses as JSON</Pill>
              {:else}
                <Pill title={parsePillTitle()}>Text, not JSON</Pill>
              {/if}
            {/if}
            <span class="wf-col-spacer"></span>
            {@render compactRun()}
            {#if selectedProbe?.text}
              <CopyButton label={copyLabel} text={copyText} />
            {/if}
          </header>
          {@render notSavedNotice()}

          {#if workflowStore.probeError}
            <p class="note error wf-probe-banner" role="alert">{workflowStore.probeError}</p>
          {/if}

          {#if selectedProbe && selectedProbe.status !== 'failed'}
            <div class="wf-summary">
              {#if stale}
                <Pill class="wf-stale">Workflow changed since this Probe</Pill>
              {/if}
              <Pill>
                Latency <span class="mono">{formatDuration(selectedProbe.durationMs)}</span>
              </Pill>
              {#if selectedProbe.usage}
                <Pill
                  title={selectedProbe.usage.inputTokens === null
                    ? 'This Probe did not report token usage'
                    : undefined}
                >
                  Tokens
                  <span class="mono k">{formatTokens(selectedProbe.usage.inputTokens)}</span>
                  →
                  <span class="mono n">{formatTokens(selectedProbe.usage.outputTokens)}</span>
                  <span class="sigma">
                    (Σ {formatTokens(selectedProbe.usage.totalTokens)})
                  </span>
                </Pill>
              {:else}
                <Pill title="This Probe did not report token usage">Tokens —</Pill>
              {/if}
              {#if hasNodePrices && selectedNodeCost !== null}
                <Pill class="inverted">Est. {formatCost(selectedNodeCost)}</Pill>
              {/if}
              {#if selectedProbe.modelId}
                <Pill>Model <span class="mono">{selectedProbe.modelId}</span></Pill>
              {/if}
              {#if selectedProbe.promptVersion}
                <Pill>Prompt <span class="mono">v{selectedProbe.promptVersion}</span></Pill>
              {/if}
              {#if selectedProbe.status === 'incomplete' && selectedProbe.stopReason}
                <Pill class="running-pill">
                  Stopped: {stopReasonLabel(selectedProbe.stopReason)}
                  <span class="mono">{selectedProbe.stopReason}</span>
                </Pill>
              {/if}
              {#if nullLines.length > 0}
                <button
                  type="button"
                  class="wf-null-jump"
                  aria-label={nullJumpAriaLabel}
                  onclick={jumpNextNull}
                >
                  {nullLines.length} null<span class="sub">· next</span>
                </button>
              {/if}
            </div>
          {:else if selectedProbe && selectedProbe.status === 'failed'}
            <div class="wf-summary">
              <Pill>
                Latency <span class="mono">{formatDuration(selectedProbe.durationMs)}</span>
              </Pill>
            </div>
          {/if}

          <div class="wf-tabs">
            <Tabs
              label="Result views"
              bind:value={workflowStore.resultTab}
              items={[
                { value: 'output', label: 'Output' },
                { value: 'input', label: 'Input' }
              ]}
            />
          </div>

          <div class="wf-result-pane">
            {#if workflowStore.probeBusy}
              <div class="wf-running-status">
                <LoadingStatus text={`Running Probe · ${formatDuration(elapsedMs)}`} />
              </div>
            {/if}

            {#if !workflowStore.probeResult && !workflowStore.probeBusy}
              <div class="wf-empty">
                <Icon name="file" size={20} />
                <p class="wf-empty-title">No Probe yet</p>
                <p class="wf-empty-body">
                  Choose a Document and run the Workflow. Each node's output appears here.
                </p>
                <p class="wf-empty-hint">
                  <kbd>{isMac ? '⌘' : 'Ctrl'}</kbd><kbd>↵</kbd>
                </p>
              </div>
            {:else if workflowStore.probeBusy && !selectedProbe?.text}
              <form class="wf-viewer-box"><Skeleton rows={8} /></form>
            {:else if selectedProbe?.status === 'failed'}
              <div class="wf-viewer-box wf-result-inner" class:dimmed={workflowStore.probeBusy}>
                {@render errorDetails(selectedProbe.error || 'This node failed.')}
                {#if selectedProbe.error?.toLowerCase().includes('connector')}
                  <a href="/connectors/">Open Connectors</a>
                {/if}
                <p class="note">No output: the node failed, so nothing is shown.</p>
              </div>
            {:else if notReachedFailed}
              <div class="wf-viewer-box wf-result-inner" class:dimmed={workflowStore.probeBusy}>
                <p class="note">
                  Not reached: the Probe stopped at {notReachedFailed}.
                  <button
                    type="button"
                    class="linkish"
                    onclick={() => {
                      if (failedNode) selectNode(failedNode.nodeId);
                    }}
                  >
                    Select failed node
                  </button>
                </p>
              </div>
            {:else if workflowStore.resultTab === 'input'}
              <div
                class="wf-viewer-box wf-result-inner wf-input-pane"
                class:dimmed={workflowStore.probeBusy}
              >
                {#if selectedNode}
                  {@const connector = connectorById(selectedNode.connectorId)}
                  {@const kind = nodeKindForConnector(connector)}
                  {#if kind === 'llm'}
                    {#each selectedNode.inputNodeIds as fromId (fromId)}
                      {@const upstream = probeByNodeId[fromId]}
                      <section class="wf-input-section">
                        <h3 class="wf-input-head">
                          <span class="wf-kind">
                            {sourceNode && fromId === sourceNode.id
                              ? operationLabel(sourceNode)
                              : badgeForConnector(
                                  connectorById(
                                    workflowStore.draft?.nodes.find((n) => n.id === fromId)
                                      ?.connectorId ?? ''
                                  )
                                )}
                          </span>
                          {nodeLabel(fromId)}
                        </h3>
                        {#if fromId === sourceNode?.id}
                          <p class="note wf-document-name">{resultDocument?.name}</p>
                        {:else if upstream?.text}
                          <MarkdownField fill value={upstream.text} class="embedded wf-md" />
                        {:else}
                          <p class="note">No output from this node.</p>
                        {/if}
                      </section>
                    {:else}
                      <p class="note">No upstream inputs.</p>
                    {/each}
                  {:else}
                    <ReadRow label="Document" value={resultDocumentLabel || '—'} />
                  {/if}
                {/if}
              </div>
            {:else if selectedProbe?.text}
              <div class="wf-result-output" class:dimmed={workflowStore.probeBusy}>
                {#if selectedParse?.kind === 'json'}
                  <header class="wf-output-subhead">
                    <span class="wf-output-label">Output</span>
                    <span
                      class="wf-meta"
                      title="Numbers and key order as JSON.parse reads them. Text shows the exact bytes."
                    >
                      {selectedParse.lines} lines · parsed view
                    </span>
                    <SegmentedControl
                      label="Output view"
                      bind:value={workflowStore.outputView}
                      items={[
                        { value: 'tree', label: 'Tree' },
                        { value: 'text', label: 'Text' }
                      ]}
                    />
                    <span class="wf-col-spacer"></span>
                    {#if workflowStore.outputView === 'tree'}
                      <Button type="button" variant="text" size="small" onclick={toggleTreeFold}>
                        {treeExpandedAll ? 'Collapse all' : 'Expand all'}
                      </Button>
                    {/if}
                  </header>
                  {#if workflowStore.outputView === 'tree'}
                    <div class="wf-json">
                      <JSONViewer
                        bind:this={jsonViewer}
                        value={selectedParse.value}
                        label={`${selectedNode?.name ?? 'Node'} output`}
                        fill
                        clampStrings={160}
                        activeLine={activeNullLine}
                      />
                    </div>
                  {:else}
                    <pre class="wf-raw wf-viewer-box">{selectedProbe.text}</pre>
                  {/if}
                {:else}
                  <header class="wf-output-subhead">
                    <span class="wf-output-label">Output</span>
                  </header>
                  <MarkdownField
                    fill
                    value={selectedProbe.text}
                    class="embedded wf-md wf-viewer-box"
                  />
                {/if}
              </div>
            {:else}
              <div class="wf-viewer-box wf-result-inner">
                <p class="note">No output for this node.</p>
              </div>
            {/if}
          </div>
        {/if}
      </section>

      <section class="wf-drawer" aria-label="Workflow nodes">
        <header class="wf-drawer-bar">
          <button
            type="button"
            class="wf-grip"
            aria-controls="wf-graph"
            aria-expanded={drawerHeight > 0}
            title="Drag up or use the arrow keys to resize"
            onpointerdown={startDrag}
            onpointermove={dragDrawer}
            onpointerup={() => {
              if (dragged && drawerHeight < Math.min(96, maxSize / 2)) drawerSize = 0;
            }}
            onkeydown={resizeKey}
            onclick={(event) => {
              if (!event.detail || !dragged)
                drawerSize = drawerHeight ? 0 : Math.round(height * 0.44);
            }}
          >
            <Icon name="branch" size={15} />
            Nodes <span class="wf-meta">{executionIds.length}</span>
            <span class="wf-grip-mark" aria-hidden="true"></span>
            <span class="wf-chevron"><Icon name="chevron" size={14} /></span>
          </button>
          <Button
            aria-controls="wf-graph"
            onclick={() => {
              timeline = !drawerHeight || !timeline;
              if (!drawerHeight) drawerSize = Math.round(height * 0.44);
            }}
          >
            {timeline && drawerHeight ? 'Graph' : 'Timeline'}
          </Button>
          <a
            class="wf-edit-graph"
            title={workflowStore.draft.graphName}
            href="/graphs/editor/?id={encodeURIComponent(workflowStore.draft.graphId)}"
          >
            Edit in Node Graphs
          </a>
        </header>
        <div
          id="wf-graph"
          class="graph-outer"
          style:height={drawerHeight + 'px'}
          hidden={!drawerHeight}
        >
          {#if drawerHeight}
            {#if timeline}
              {#key workflowStore.probeBusy || workflowStore.probeResult}
                <ProbeTimeline
                  nodes={workflowStore.probeResult?.nodes ?? []}
                  busy={workflowStore.probeBusy}
                  {costFor}
                  selected={workflowStore.selectedNodeId}
                  onselect={selectNode}
                />
              {/key}
            {:else}
              {#key workflowStore.draft.workflowId}
                <GraphCanvas
                  nodes={drawerNodes}
                  onposition={(id: string, position: GraphPosition) => {
                    drawerNodes = drawerNodes.map((node) =>
                      node.id === id ? { ...node, position } : node
                    );
                  }}
                  {connectorById}
                  selectedId={workflowStore.selectedNodeId}
                  outcomes={dagOutcomes}
                  sinkIds={workflowStore.probeSinkIds}
                  onselect={selectNode}
                  onchoosefile={fileNode && !workflowStore.probeBusy ? browseDocument : undefined}
                  onstatus={(id: string) => {
                    statusId = id;
                  }}
                  label="Workflow graph preview"
                />
              {/key}
            {/if}
          {/if}
        </div>
      </section>
    </div>
  {/if}
</div>

<style>
  .workflows-page {
    block-size: calc(100dvh - var(--h-topbar));
    display: grid;
    grid-template-rows: auto minmax(0, 1fr);
    container-type: inline-size;
    overflow: clip;
  }
  .wf-bar {
    display: flex;
    align-items: center;
    gap: 12px;
    padding-inline: 16px;
    background: var(--uhead);
    border-block-end: 1px solid var(--uline);
    box-shadow: var(--uheadshadow);
    position: relative;
    z-index: 2;
    min-block-size: 52px;
  }
  .wf-title {
    text-decoration: none;
    margin: 0;
    font: 600 18px/1 var(--font-ui);
    color: var(--ufg);
    letter-spacing: -0.01em;
  }
  .wf-sep {
    font: 300 18px var(--font-ui);
    color: var(--ufg3);
  }
  .wf-bar-spacer {
    flex: 1;
  }
  .wf-saved {
    margin: 0;
    overflow-wrap: anywhere;
    font: 500 15px/1.3 var(--font-ui);
    color: var(--ufg);
  }
  :global(.wf-stale)::before {
    content: '';
    inline-size: 6px;
    block-size: 6px;
    border-radius: 50%;
    background: var(--warn);
    margin-inline-end: 6px;
  }
  .wf-loading {
    padding: 24px 16px;
    display: grid;
    gap: 16px;
    align-content: start;
    overflow: auto;
  }
  .wf-workbench {
    display: grid;
    grid-template-columns: var(--wf-run-w) minmax(0, 1fr);
    grid-template-rows: minmax(0, 1fr) auto;
    --panel-size: min(var(--requested-width), 100cqi - 360px);
    --probe-width: var(--panel-size);
    --rail-width: 20px;
    --wf-run-w: var(--probe-width);
    overflow: clip;
    min-block-size: 0;
    position: relative;
  }
  .wf-workbench.probe-closed {
    --wf-run-w: var(--rail-width);
  }
  .wf-workbench::before {
    content: '';
    position: absolute;
    inset-block: 0;
    inset-inline-start: 0;
    inline-size: var(--rail-width);
    background: var(--uhead);
    border-inline-end: 1px solid var(--uline);
  }
  .wf-drawer {
    min-inline-size: 0;
    background: var(--upwell);
    border-block-start: 1px solid var(--uline);
  }
  .wf-drawer-bar {
    position: relative;
    gap: 8px;
    display: flex;
    align-items: center;
    background: var(--uhead);
    padding-inline-end: 16px;
  }
  .wf-grip {
    flex: 1;
    display: flex;
    align-items: center;
    gap: 8px;
    min-block-size: 44px;
    padding-inline: 16px;
    background: transparent;
    border: 0;
    color: var(--ufg);
    font: 600 13px var(--font-ui);
    touch-action: none;
    user-select: none;
    cursor: ns-resize;
  }
  /* Centered on the bar, which spans the Result column, not on the stretch left of the buttons. */
  .wf-grip-mark {
    position: absolute;
    inset: 50% auto auto 50%;
    translate: -50% -50%;
    inline-size: 44px;
    block-size: 4px;
    border-radius: 4px;
    background: var(--ufg3);
  }
  .wf-grip:is(:focus-visible, :active) .wf-grip-mark {
    background: var(--key);
  }
  @media (hover: hover) and (pointer: fine) {
    .wf-grip:hover .wf-grip-mark {
      background: var(--key);
    }
  }
  .wf-chevron {
    display: flex;
    margin-inline-start: auto;
  }
  .wf-grip[aria-expanded='false'] .wf-chevron {
    rotate: 180deg;
  }
  .wf-step {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    align-items: start;
    justify-items: start;
    gap: 8px;
    overflow-wrap: anywhere;
  }
  .wf-step strong {
    font-weight: 600;
    color: var(--ufg);
  }
  .wf-step .wf-meta {
    margin-block-start: 3px;
    line-height: 1.45;
  }
  .wf-error label {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 6px;
  }
  .wf-error textarea {
    display: block;
    block-size: auto;
    min-block-size: 4lh;
    max-block-size: 40dvh;
    padding: 10px;
    line-height: 1.5;
    overflow-wrap: anywhere;
    resize: vertical;
    user-select: text;
  }
  .wf-price-caption,
  :global(.wf-status) {
    overflow-wrap: anywhere;
  }
  :global(.modal.wf-status) {
    position: fixed;
    inset-block: 0;
    inset-inline-end: 0;
    z-index: 1001;
    inline-size: min(560px, 100%);
    max-block-size: none;
    border: 0;
    border-inline-start: 1px solid var(--uline);
    border-radius: 0;
    display: flex;
    flex-direction: column;
    overflow: auto;
    overscroll-behavior: contain;
  }
  :global(.wf-status .modal-body) {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 12px;
    min-block-size: 0;
  }
  :global(.wf-status) .wf-output-subhead {
    padding: 0;
  }
  :global(.wf-status) .wf-raw {
    margin: 0;
    min-block-size: 6lh;
    overscroll-behavior: contain;
    user-select: text;
  }
  @media (prefers-reduced-motion: no-preference) {
    :global(.wf-status) {
      animation: status-in var(--duration-panel) var(--ease-out);
    }
  }
  @keyframes status-in {
    from {
      translate: 100% 0;
    }
  }
  .wf-step > div {
    min-inline-size: 0;
    justify-self: end;
    text-align: end;
  }
  .wf-col {
    display: flex;
    flex-direction: column;
    min-block-size: 0;
    min-inline-size: 0;
  }
  .wf-col-head {
    flex-wrap: wrap;
    padding-block: 6px;
    overflow-wrap: anywhere;
    flex: none;
    display: flex;
    align-items: center;
    gap: 10px;
    padding-inline: 16px;
    min-block-size: 48px;
    border-block-end: 1px solid var(--uline);
  }
  .wf-col-title {
    margin: 0;
    font: 700 15px var(--font-ui);
    color: var(--ufg);
  }
  .wf-meta {
    font: 400 11.5px var(--font-mono);
    color: var(--ufg3);
    font-variant-numeric: tabular-nums;
  }
  .wf-col-spacer {
    flex: 1;
  }
  .wf-edit-graph {
    font: 500 12px var(--font-ui);
    color: var(--ufg2);
    text-decoration: none;
  }
  @media (hover: hover) and (pointer: fine) {
    .wf-edit-graph:hover {
      color: var(--ufg);
      text-decoration: underline;
    }
  }
  .graph-outer {
    overflow: clip;
  }
  /* A size container, so each Display can fit the height the Nodes drawer leaves. */
  .display-results {
    container-type: size;
    flex: 1 1 0;
    display: flex;
    flex-direction: column;
    gap: 24px;
    overflow: auto;
    overscroll-behavior: contain;
    min-block-size: 0;
    padding: 16px;
  }
  .wf-col-result {
    background: var(--uresult);
    overflow: auto;
  }
  .wf-node-name {
    font: 500 13px var(--font-ui);
    color: var(--ufg2);
  }
  .wf-summary {
    flex: none;
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    padding: 10px 16px;
    border-block-end: 1px solid var(--uline);
    align-items: center;
  }
  .wf-tabs {
    flex: none;
  }
  .wf-summary .mono {
    font-family: var(--font-mono);
    font-variant-numeric: tabular-nums;
  }
  .wf-summary .sigma {
    color: var(--ufg3);
    font-size: 12px;
  }
  .wf-null-jump {
    block-size: 28px;
    padding: 0 10px;
    border: 0;
    border-radius: 7px;
    background: var(--badbg);
    color: var(--bad);
    font: 700 13.5px var(--font-ui);
    cursor: pointer;
  }
  .wf-null-jump .sub {
    font-weight: 500;
    font-size: 12.5px;
  }
  @media (hover: hover) and (pointer: fine) {
    .wf-null-jump:hover {
      background: color-mix(in oklch, var(--bad) 16%, transparent);
    }
  }
  @media (prefers-reduced-motion: no-preference) {
    .wf-null-jump:active {
      scale: 0.97;
      transition: scale var(--duration-press) ease;
    }
  }
  .wf-result :global(.tabs),
  .wf-tabs:global(.tabs) {
    justify-content: flex-start;
    padding-inline: 16px;
  }
  .wf-result-pane {
    flex: 1 1 auto;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
    position: relative;
    overflow: auto;
    overscroll-behavior: contain;
  }
  .wf-result :global(.gf-tab-content) {
    padding-block: 0;
    flex: 1 1 auto;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
  }
  .wf-running-status {
    position: sticky;
    inset-block-start: 0;
    z-index: 1;
    padding: 8px 16px;
    background: var(--uresult);
  }
  .dimmed {
    opacity: 0.4;
  }
  @media (prefers-reduced-motion: no-preference) {
    .dimmed {
      transition: opacity 200ms ease;
    }
  }
  .wf-empty {
    margin: auto;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    max-inline-size: 320px;
    text-align: center;
    color: var(--ufg3);
    padding: 24px;
  }
  .wf-empty-title {
    margin: 0;
    font: 600 15px var(--font-ui);
    color: var(--ufg);
  }
  .wf-empty-body {
    margin: 0;
    font-size: 13px;
  }
  .wf-empty-hint kbd {
    font: 500 11px var(--font-mono);
    padding: 1px 5px;
    border-radius: 4px;
    background: var(--upill);
    margin-inline: 2px;
  }
  .wf-output-subhead {
    flex: none;
    display: flex;
    align-items: center;
    gap: 10px;
    min-block-size: 40px;
    padding-inline: 16px;
  }
  .wf-output-label {
    font: 700 12px var(--font-ui);
    color: var(--ufg2);
  }
  .wf-result-output {
    flex: 1 1 auto;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
  }
  .wf-viewer-box {
    margin: 12px 16px 16px;
    border: 1px solid var(--uoutline);
    border-radius: 10px;
    background: var(--uout);
    padding: 10px 16px;
    overflow: auto;
    flex: 1 1 auto;
    min-block-size: 0;
  }
  .wf-raw {
    margin: 12px 16px 16px;
    border: 1px solid var(--uoutline);
    border-radius: 10px;
    background: var(--uout);
    padding: 10px 16px;
    font: 400 12.5px/1.7 var(--font-mono);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    overflow: auto;
    flex: 1 1 auto;
    min-block-size: 0;
  }
  .wf-json {
    margin: 0 16px 16px;
    flex: 1 1 auto;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
  }
  .wf-json :global(.jsonbox) {
    block-size: 100%;
    flex: 1 1 auto;
  }
  .wf-document-name {
    overflow-wrap: anywhere;
  }
  .wf-input-pane {
    display: flex;
    flex-direction: column;
    gap: 16px;
    overflow: auto;
  }
  .wf-input-section {
    flex: 1 1 auto;
    min-block-size: min(12rem, 28dvh);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .wf-input-head {
    margin: 0 0 8px;
    font: 600 13px var(--font-ui);
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .wf-kind {
    font: 600 10px var(--font-mono);
    text-transform: uppercase;
    color: var(--ufg3);
  }
  .wf-col-probe {
    grid-row: 1 / 3;
    inline-size: var(--probe-width);
    background: var(--urun);
    border-inline-end: 1px solid var(--urunline);
    box-shadow: var(--urunshadow);
    z-index: 1;
    overflow: clip;
  }
  .wf-probe-body {
    flex: 1 1 auto;
    min-block-size: 0;
    overflow: auto;
    overscroll-behavior: contain;
    padding: 16px;
    display: flex;
    flex-direction: column;
    gap: 20px;
  }
  .wf-probe-foot {
    flex: none;
    padding: 12px 16px 16px;
    border-block-start: 1px solid var(--urunline);
    background: var(--urun);
  }
  .wf-run-status .kbd {
    font: 500 11px var(--font-mono);
    opacity: 0.6;
    margin-inline-start: 6px;
  }
  .wf-price-caption {
    margin: 0;
    font-size: 12px;
    color: var(--ufg2);
  }
  .wf-price-grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 8px;
  }
  .wf-swatch {
    display: inline-block;
    inline-size: 8px;
    block-size: 8px;
    border-radius: 2px;
    background: var(--ufg3);
    margin-inline-end: 6px;
  }
  .wf-swatch[data-kind='llm'] {
    background: var(--key);
  }
  .wf-swatch[data-failed='true'] {
    background: var(--bad);
  }
  .probe-closed .wf-col-probe {
    translate: -100% 0;
    visibility: hidden;
  }
  .wf-workbench :global(.wf-knob) {
    position: absolute;
    inset-block-start: 50%;
    inset-inline-start: 0;
    translate: calc(var(--probe-width) - 50%) -50%;
    z-index: 3;
  }
  .probe-closed :global(.wf-knob) {
    translate: calc(var(--rail-width) / 2 - 50%) -50%;
    block-size: 32px;
  }
  @media (prefers-reduced-motion: no-preference) {
    .animateProbe:not(:has(:global(.panel-resize:active))) {
      transition: grid-template-columns var(--duration-sidebar) var(--ease-out);
    }
    .animateProbe .wf-col-probe {
      transition:
        translate var(--duration-sidebar) var(--ease-out),
        visibility var(--duration-sidebar) allow-discrete;
    }
    .animateProbe:where(:not(:has(:global(.panel-resize:active)))) :global(.wf-knob) {
      transition: translate var(--duration-sidebar) var(--ease-out);
    }
    .animateProbe :global(.panel-knob-arrow) {
      transition: rotate var(--duration-ui) var(--ease-out);
    }
  }
  .wf-probe-banner {
    margin: 0;
    padding: 8px 16px;
  }
  .wf-unsaved-note {
    margin: 12px 16px 0;
    padding-block: 8px;
  }
  .linkish {
    background: none;
    border: 0;
    padding: 0;
    color: var(--key);
    font: inherit;
    cursor: pointer;
    text-decoration: underline;
  }
  .mono {
    font-family: var(--font-mono);
    font-variant-numeric: tabular-nums;
  }

  @container (width < 720px) {
    .wf-workbench :global(.panel-resize) {
      display: none;
    }
    .wf-workbench {
      --probe-width: min(300px, 100cqi - 16px);
      grid-template-columns: var(--rail-width) minmax(0, 1fr);
    }
    .wf-col-result,
    .wf-drawer {
      grid-column: 2;
    }
    .wf-col-probe {
      position: absolute;
      z-index: 2;
      inset-block: 0;
      inset-inline-start: 0;
    }
  }

  @container (max-width: 760px) {
    .wf-bar {
      flex-wrap: wrap;
      row-gap: 8px;
      block-size: auto;
      padding-block: 8px;
    }
    .wf-saved {
      min-inline-size: 0;
      flex: 1 1 150px;
    }
    .wf-grip {
      padding-inline: 12px;
    }
    .wf-edit-graph {
      font-size: 11px;
    }
  }
  @container (width < 480px) {
    .wf-drawer-bar {
      flex-wrap: wrap;
    }
    .wf-grip-mark {
      display: none;
    }
  }
</style>
