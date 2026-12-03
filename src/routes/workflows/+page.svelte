<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import {
    Button,
    Chip,
    ConfirmDialog,
    CopyButton,
    FieldGroup,
    FileDrop,
    Icon,
    Input,
    JSONViewer,
    LoadingButton,
    LoadingStatus,
    Pill,
    ReadRow,
    RunButton,
    SegmentedControl,
    Select,
    Skeleton,
    Tabs
  } from '$goldfin/lib/index.js';
  import MarkdownField from '#lib/MarkdownField.svelte';
  import { DOCUMENT_ACCEPT, validateDocument } from '#lib/ocr/documents.js';
  import DagView from '#lib/workflows/DagView.svelte';
  import { dagGeometry } from '#lib/workflows/graph-geometry.ts';
  import WorkflowNodeEditor from '#lib/workflows/WorkflowNodeEditor.svelte';
  import ProbeWaterfall from '#lib/workflows/ProbeWaterfall.svelte';
  import {
  badgeForProvider,
  connectorShowsModels,
  nodeKindForProvider,
  type WorkflowNodeDraft
} from '#lib/workflows/api.ts';
  import { layeredLayout } from '#lib/workflows/graph.ts';
  import { validateWorkflowGraph } from '#lib/workflows/graph.ts';
  import {
    addWorkflowNode,
    deleteSelectedWorkflow,
    dirtyPromptIds,
    disposeWorkflowsPage,
    isAnyPromptDirty,
    isPromptDirty,
    isWorkflowDraftDirty,
    loadWorkflowPage,
    nodeLabel,
    probeStale,
    saveAndRunProbe,
    saveWorkflowDraft,
    selectNode,
    selectWorkflow,
    setModelPrice,
    setWorkflowName,
    startNewWorkflow,
    stopWorkflowProbe,
    workflowStore,
    workflowSelectItems
  } from '#lib/workflows/store.svelte.js';
  import {
    estimateCost,
    formatCost,
    formatDuration,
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

  let workbenchEl = $state<HTMLDivElement | null>(null);
  let dagOuterEl = $state<HTMLDivElement | null>(null);
  let probeOpen = $state(true);
  let runButton = $state<{ trigger: () => void } | null>(null);
  let jsonViewer = $state<{ collapseAll: () => void; expandAll: () => void } | null>(null);
  let nullJumpIndex = $state(-1);
  let tickNow = $state(0);
  let treeExpandedAll = $state(false);
  let elapsedTimer: ReturnType<typeof setInterval> | undefined;

  onMount(() => {
    void loadWorkflowPage();
  });

  let probeInitialSynced = false;
  $effect(() => {
    const el = workbenchEl;
    if (!el || probeInitialSynced) return;
    probeOpen = el.clientWidth >= 1100;
    probeInitialSynced = true;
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

  const selectItems = $derived(workflowSelectItems());

  function providerType(connectorId: string): string | undefined {
    return workflowStore.connectors.find(connector => connector.id === connectorId)?.providerType;
  }

  const documentValidation = $derived(
    workflowStore.probeDocument ? validateDocument(workflowStore.probeDocument) : null
  );

  const graphValidation = $derived.by(() => {
    const draft = workflowStore.draft;
    if (!draft) return null;
    const v = validateWorkflowGraph(draft.name, draft.nodes, providerType);
    return v.kind === 'invalid' ? v.message : null;
  });

  const dagGeo = $derived(
    workflowStore.draft && workflowStore.draft.nodes.length > 0
      ? dagGeometry(workflowStore.draft.nodes)
      : null
  );

  $effect(() => {
    const id = workflowStore.selectedNodeId;
    const el = dagOuterEl;
    if (!id || !el) return;
    el.querySelector<HTMLElement>('.dag-node[aria-pressed="true"]')?.scrollIntoView({
      block: 'nearest',
      inline: 'nearest'
    });
  });

  const runPlan = $derived(
    saveAndRunPlan({
      workflowDirty: isWorkflowDraftDirty(),
      promptDirtyIds: dirtyPromptIds(),
      documentMissing: !workflowStore.probeDocument,
      documentInvalid: documentValidation,
      graphInvalid: graphValidation,
      workflowUnsaved: !workflowStore.draft?.workflowId
    })
  );

  const runDisabled = $derived(workflowStore.saving || runPlan.blocked !== null);

  const saveEnabled = $derived.by(() => {
    const draft = workflowStore.draft;
    if (!draft || workflowStore.saving || workflowStore.probeBusy) return false;
    return !draft.workflowId || isWorkflowDraftDirty() || isAnyPromptDirty();
  });

  const showUnsaved = $derived(
    isWorkflowDraftDirty() || isAnyPromptDirty() || Boolean(workflowStore.draft && !workflowStore.draft.workflowId)
  );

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
    const nodes = workflowStore.probeResult?.nodes ?? [];
    if (nodes.length === 0) return { tone: 'stopped' as const, text: 'Ready' };
    const summary = probeSummary(nodes, workflowStore.pricing, nodePriceKeys(), llmNodeCount());
    if (summary.chip === 'error') return { tone: 'error' as const, text: 'Probe failed' };
    if (summary.chip === 'running') return { tone: 'running' as const, text: 'Stopped early' };
    return { tone: 'ok' as const, text: 'Probe finished' };
  });

  const selectedNode = $derived(
    workflowStore.draft?.nodes.find(node => node.id === workflowStore.selectedNodeId) ?? null
  );

  const probeByNodeId = $derived(
    Object.fromEntries((workflowStore.probeResult?.nodes ?? []).map(item => [item.nodeId, item]))
  );

  const executionIds = $derived.by(() => {
    const draft = workflowStore.draft;
    if (!draft) return [];
    return layeredLayout(draft.nodes).flatMap(layer => layer);
  });

  const failStopIndex = $derived.by(() => {
    for (let i = 0; i < executionIds.length; i++) {
      const id = executionIds[i];
      if (!id) continue;
      if (probeByNodeId[id]?.status === 'failed') return i;
    }
    return -1;
  });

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
      } else if (failStopIndex >= 0 && i > failStopIndex) {
        outcomes[id] = { tone: 'muted', text: 'Not reached' };
      }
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
      const provider = providerType(node.connectorId);
      if (!provider || nodeKindForProvider(provider) !== 'llm') continue;
      if (!node.connectorId || !node.modelId) continue;
      keys[node.id] = pricingKey(node.connectorId, node.modelId);
    }
    return keys;
  }

  const priceKeysRecord = $derived(nodePriceKeys());

  function llmNodeCount(): number {
    return Object.keys(priceKeysRecord).length;
  }

  const distinctPriceKeys = $derived(
    [...new Set(Object.values(priceKeysRecord))]
  );

  const waterfallNodes = $derived.by(() => {
    const draft = workflowStore.draft;
    if (!draft) return [];
    return executionIds
      .map(id => draft.nodes.find(node => node.id === id))
      .filter((node): node is NonNullable<typeof node> => Boolean(node))
      .map(node => {
        const provider = providerType(node.connectorId);
        const kind = provider ? (nodeKindForProvider(provider) === 'llm' ? 'llm' : 'ocr') : 'ocr';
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
      ? new Date(workflowStore.probeFinishedAt).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
      : ''
  );

  const selectedNodeCost = $derived.by(() => {
    const key = workflowStore.selectedNodeId ? priceKeysRecord[workflowStore.selectedNodeId] : undefined;
    if (!key || !selectedProbe?.usage) return null;
    return estimateCost(selectedProbe.usage, workflowStore.pricing[key]);
  });

  const hasNodePrices = $derived.by(() => {
    const key = workflowStore.selectedNodeId ? priceKeysRecord[workflowStore.selectedNodeId] : undefined;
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
    const provider = providerType(node.connectorId);
    const kind = provider ? nodeKindForProvider(provider) : null;
    if (kind !== 'llm') {
      const file = workflowStore.probeDocument;
      return file ? `${file.name} · ${(file.size / 1024).toFixed(1)} KB` : '';
    }
  return node.inputNodeIds
      .map(fromId => {
        const name = nodeLabel(fromId);
        const text = probeByNodeId[fromId]?.text ?? '';
        return `## ${name}\n\n${text}`;
      })
      .join('\n\n');
  }

  function llmRunsLabel(node: WorkflowNodeDraft): string {
    const prompt = workflowStore.prompts.find(p => p.id === node.promptId);
    const ver = prompt?.latestVersion?.version;
    const dirty = isPromptDirty(node.promptId);
    if (ver === undefined) return '· no Prompt';
    if (dirty) return `· Prompt v${ver + 1} (saves on run)`;
    return `· Prompt v${ver}`;
  }

  function whatRunsValue(node: WorkflowNodeDraft): string {
    const provider = providerType(node.connectorId);
    const badge = badgeForProvider(provider);
    if (nodeKindForProvider(provider ?? '') === 'llm') {
      return `${node.modelId || '—'} ${llmRunsLabel(node)}`.trim();
    }
    if (connectorShowsModels(provider ?? '') && node.modelId) return node.modelId;
    return badge;
  }

  function toggleProbePanel(): void {
    probeOpen = !probeOpen;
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

  const notReachedFailed = $derived.by(() => {
    if (!selectedNode || selectedProbe) return null;
    if (failStopIndex < 0) return null;
    const idx = executionIds.indexOf(selectedNode.id);
    if (idx <= failStopIndex) return null;
    const failedId = executionIds[failStopIndex];
    const failed = failedId ? probeByNodeId[failedId] : undefined;
    return failed?.nodeName ?? 'a failed node';
  });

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

  async function handleSave(): Promise<void> {
    await saveWorkflowDraft();
  }
</script>

<svelte:head>
  <title>Workflows · Goldfin</title>
</svelte:head>

<svelte:window onkeydown={handleKeydown} />

<div class="workflows-page workbench-page">
  <header class="wf-bar workflows-toolbar">
    <h1 class="wf-title">Workflows</h1>
    {#if workflowStore.listState === 'loaded'}
      <span class="wf-sep" aria-hidden="true">/</span>
      {#if selectItems.length > 0}
        <div class="wf-saved">
          <Select
            type="single"
            label="Saved workflow"
            items={selectItems}
            placeholder="Choose a Workflow"
            bind:value={() => workflowStore.selection ?? '', (value: string) => selectWorkflow(value)}
            disabled={workflowStore.saving || workflowStore.probeBusy || workflowStore.deleteBusy}
          />
        </div>
      {/if}
      <Button
        type="button"
        variant="neutral"
        disabled={workflowStore.saving || workflowStore.probeBusy || workflowStore.deleteBusy}
        onclick={() => startNewWorkflow()}
      >
        <Icon name="branch" size={16} />
        New workflow
      </Button>
    {/if}
    <span class="wf-bar-spacer"></span>
    {#if workflowStore.listState === 'loaded' && workflowStore.draft}
      <Chip role="status" aria-live="polite" tone={statusChip.tone}>{statusChip.text}</Chip>
      {#if showUnsaved}
        <Pill class="wf-unsaved">Unsaved changes</Pill>
      {/if}
      {#if workflowStore.saveNotice}
        <span class="wf-save-notice" role="status">{workflowStore.saveNotice}</span>
      {/if}
      {#if workflowStore.saveError}
        <span class="wf-save-notice error" role="alert">{workflowStore.saveError}</span>
      {/if}
      <LoadingButton
        variant="primary"
        busy={workflowStore.saving}
        idle="Save"
        working="Saving…"
        disabled={!saveEnabled}
        onclick={() => void handleSave()}
      />
      {#if workflowStore.selection}
        <ConfirmDialog
          iconTrigger
          tone="bad"
          icon="trash"
          trigger="Delete workflow"
          title="Delete this Workflow?"
          description="This removes the saved Workflow. Connectors and Prompts stay."
          action="Delete"
          onConfirm={() => deleteSelectedWorkflow()}
        />
      {/if}
    {/if}
  </header>

  {#if workflowStore.listState === 'loading' || workflowStore.listState === 'idle'}
    <div class="wf-loading">
      <Skeleton rows={6} />
    </div>
  {:else if workflowStore.listState === 'failed'}
    <div class="wf-loading">
      <p class="note error" role="alert">{workflowStore.listError}</p>
      <Button type="button" onclick={() => loadWorkflowPage()}>Retry</Button>
    </div>
  {:else if !workflowStore.draft}
    <div class="wf-loading">
      <p class="note">Choose a saved Workflow from the bar or start a new one.</p>
    </div>
  {:else}
    <div
      class="wf-workbench"
      class:probe-open={probeOpen}
      class:probe-closed={!probeOpen}
      bind:this={workbenchEl}
    >
      <section class="wf-col wf-col-node" aria-label="Node column">
        <header class="wf-col-head">
          <h2 class="wf-col-title">Graph</h2>
          <span class="wf-meta">{workflowStore.draft.nodes.length} nodes</span>
          <span class="wf-col-spacer"></span>
          <Button
            type="button"
            size="small"
            disabled={workflowStore.saving || workflowStore.probeBusy}
            onclick={() => addWorkflowNode()}
          >
            Add node
          </Button>
        </header>
        <div class="wf-col-body wf-node-body">
          <div class="wf-name-row">
            <Input
              label="Workflow name"
              maxlength={80}
              required
              bind:value={() => workflowStore.draft?.name ?? '', setWorkflowName}
              disabled={workflowStore.saving || workflowStore.probeBusy}
            />
          </div>
          <div
            class="dag-outer"
            bind:this={dagOuterEl}
            style:--dag-h={dagGeo ? `${dagGeo.height}px` : '0px'}
          >
            <DagView
              nodes={workflowStore.draft.nodes}
              {providerType}
              selectedId={workflowStore.selectedNodeId}
              outcomes={dagOutcomes}
              sinkIds={workflowStore.probeSinkIds}
              onselect={selectNode}
            />
          </div>
          {#if selectedNode}
            <div class="wf-editor-wrap">
              <WorkflowNodeEditor node={selectedNode} />
            </div>
          {:else if workflowStore.draft.nodes.length > 0}
            <p class="note">Select a node in the graph.</p>
          {/if}
        </div>
      </section>

      <section class="wf-col wf-col-result wf-result" aria-label="Result column">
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
          {#if selectedProbe?.text}
            <CopyButton label={copyLabel} text={copyText} />
          {/if}
        </header>

        {#if workflowStore.probeError}
          <p class="note error wf-probe-banner" role="alert">{workflowStore.probeError}</p>
        {/if}

        {#if selectedProbe && selectedProbe.status !== 'failed'}
          <div class="wf-summary">
            {#if stale}
              <Pill class="wf-stale">Workflow changed since this Probe</Pill>
            {/if}
            <Pill>Latency <span class="mono">{formatDuration(selectedProbe.durationMs)}</span></Pill>
            {#if selectedProbe.usage}
              <Pill
                title={selectedProbe.usage.inputTokens === null ? 'This Probe did not report token usage' : undefined}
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
              <button type="button" class="wf-null-jump" aria-label={nullJumpAriaLabel} onclick={jumpNextNull}>
                {nullLines.length} null<span class="sub">· next</span>
              </button>
            {/if}
          </div>
        {:else if selectedProbe && selectedProbe.status === 'failed'}
          <div class="wf-summary">
            <Pill>Latency <span class="mono">{formatDuration(selectedProbe.durationMs)}</span></Pill>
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
              <p class="wf-empty-body">Choose a Document and run the Workflow. Each node's output appears here.</p>
              <p class="wf-empty-hint">
                <kbd>{isMac ? '⌘' : 'Ctrl'}</kbd><kbd>↵</kbd>
              </p>
            </div>
          {:else if workflowStore.probeBusy && !selectedProbe?.text}
            <form class="wf-viewer-box"><Skeleton rows={8} /></form>
          {:else if selectedProbe?.status === 'failed'}
            <div class="wf-viewer-box wf-result-inner" class:dimmed={workflowStore.probeBusy}>
              <p class="note error" role="alert">
                {selectedProbe.error ?? 'This node failed.'}
                {#if selectedProbe.error?.toLowerCase().includes('connector')}
                  <a href="/connectors/"> Open Connectors</a>
                {/if}
              </p>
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
                    const id = failStopIndex >= 0 ? executionIds[failStopIndex] : undefined;
                    if (id) selectNode(id);
                  }}
                >
                  Select failed node
                </button>
              </p>
            </div>
          {:else if workflowStore.resultTab === 'input'}
            <div class="wf-viewer-box wf-result-inner wf-input-pane" class:dimmed={workflowStore.probeBusy}>
              {#if selectedNode}
                {@const provider = providerType(selectedNode.connectorId)}
                {@const kind = provider ? nodeKindForProvider(provider) : null}
                {#if kind === 'llm'}
                  {#each selectedNode.inputNodeIds as fromId (fromId)}
                    {@const upstream = probeByNodeId[fromId]}
                    <section class="wf-input-section">
                      <h3 class="wf-input-head">
                        <span class="wf-kind">{badgeForProvider(providerType(workflowStore.draft?.nodes.find(n => n.id === fromId)?.connectorId ?? ''))}</span>
                        {nodeLabel(fromId)}
                      </h3>
                      {#if upstream?.text}
                        <MarkdownField fill value={upstream.text} class="embedded wf-md" />
                      {:else}
                        <p class="note">No output from this node.</p>
                      {/if}
                    </section>
                  {:else}
                    <p class="note">No upstream inputs.</p>
                  {/each}
                {:else}
                  <ReadRow
                    label="Document"
                    value={workflowStore.probeDocument
                      ? `${workflowStore.probeDocument.name} · ${(workflowStore.probeDocument.size / 1024).toFixed(1)} KB`
                      : '—'}
                  />
                {/if}
              {/if}
            </div>
          {:else if selectedProbe?.text}
            <div class="wf-result-output" class:dimmed={workflowStore.probeBusy}>
              {#if selectedParse?.kind === 'json'}
                <header class="wf-output-subhead">
                  <span class="wf-output-label">Output</span>
                  <span class="wf-meta" title="Numbers and key order as JSON.parse reads them. Text shows the exact bytes.">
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
                <MarkdownField fill value={selectedProbe.text} class="embedded wf-md wf-viewer-box" />
              {/if}
            </div>
          {:else}
            <div class="wf-viewer-box wf-result-inner">
              <p class="note">No output for this node.</p>
            </div>
          {/if}
        </div>
      </section>

      <aside
        id="wf-probe-panel"
        class="wf-col wf-col-probe"
        class:drawer-open={probeOpen}
        class:drawer-closed={!probeOpen}
        aria-label="Probe panel"
      >
        <header class="wf-col-head">
          <h2 class="wf-col-title">Probe</h2>
        </header>
        <div class="wf-probe-body">
          <FileDrop
            bind:file={workflowStore.probeDocument}
            accept={DOCUMENT_ACCEPT}
            label="Document"
            name="Choose a Document"
            disabled={workflowStore.probeBusy}
          />
          {#if documentValidation}
            <p class="note error" role="alert">{documentValidation}</p>
          {/if}

          <FieldGroup label="What runs" aside={`${workflowStore.draft.nodes.length} nodes`}>
            {#each executionIds as nodeId (nodeId)}
              {@const node = workflowStore.draft?.nodes.find(n => n.id === nodeId)}
              {#if node}
                <ReadRow
                  label={`${badgeForProvider(providerType(node.connectorId))} · ${node.name.trim() || node.id}`}
                  value={whatRunsValue(node)}
                />
              {/if}
            {/each}
          </FieldGroup>

          <FieldGroup label="Sent with the prompt">
            <ReadRow label="Extras" value="Nothing else" />
            <p class="field-desc">
              No output schema, response format, temperature or token limit. Provider defaults apply.
            </p>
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
                  bind:value={() => String(workflowStore.pricing[key]?.input ?? ''), (raw: string) => setModelPrice(key, 'input', raw)}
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
                  bind:value={() => String(workflowStore.pricing[key]?.output ?? ''), (raw: string) => setModelPrice(key, 'output', raw)}
                >
                  {#snippet prefix()}<span>$</span>{/snippet}
                  {#snippet suffix()}<span class="unit">/ 1M out</span>{/snippet}
                </Input>
              </div>
              {#if (workflowStore.pricing[key]?.input ?? null) !== null || (workflowStore.pricing[key]?.output ?? null) !== null}
                <Button type="button" variant="link" onclick={() => clearPricing(key)}>Clear</Button>
              {/if}
            {/each}
          </FieldGroup>

          <FieldGroup
            label="Last Probe"
            aside={workflowStore.probeResult ? `${finishedClock} · ${wallLabel}` : 'No Probe yet'}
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
                    <span class="wf-swatch" data-kind={item.kind} data-failed={item.status === 'failed'}></span>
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
            runningText="Running Probe…"
            doneText="Probe finished."
            stoppedText="Probe stopped."
            disabled={workflowStore.probeBusy ? false : runDisabled}
            onRun={saveAndRunProbe}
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

      <button
        type="button"
        class="wf-knob"
        class:closed={!probeOpen}
        aria-expanded={probeOpen}
        aria-controls="wf-probe-panel"
        aria-label={probeOpen ? 'Hide Probe panel' : 'Show Probe panel'}
        onclick={toggleProbePanel}
      >
        <Icon name="chevron" size={10} />
      </button>
    </div>
  {/if}
  {#if workflowStore.saveError}
    <p class="note error wf-save-error" role="alert">{workflowStore.saveError}</p>
  {/if}
</div>

<style>
  .workflows-page {
    block-size: calc(100dvh - var(--h-topbar));
    display: grid;
    grid-template-rows: 52px minmax(0, 1fr);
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
    min-inline-size: 200px;
    max-inline-size: 280px;
  }
  .wf-bar :global(.dd > .label) {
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
  :global(.wf-unsaved)::before {
    content: '';
    inline-size: 6px;
    block-size: 6px;
    border-radius: 50%;
    background: var(--warn);
    margin-inline-end: 6px;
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
    grid-template-columns: minmax(320px, 5fr) minmax(440px, 7fr) var(--wf-run-w, 300px);
    --wf-run-w: 300px;
    min-block-size: 0;
    position: relative;
  }
  .wf-workbench.probe-closed {
    --wf-run-w: 0px;
  }
  @media (prefers-reduced-motion: no-preference) {
    .wf-workbench {
      transition: grid-template-columns var(--duration-panel) var(--ease-out);
    }
  }
  .wf-col {
    display: flex;
    flex-direction: column;
    min-block-size: 0;
    min-inline-size: 0;
  }
  .wf-col-head {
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
  .wf-col-body {
    flex: 1 1 auto;
    min-block-size: 0;
    overflow: auto;
    overscroll-behavior: contain;
    scrollbar-gutter: stable;
  }
  .wf-col-node {
    background: var(--uprompt);
  }
  .wf-node-body {
    display: flex;
    flex-direction: column;
    padding-block-end: 16px;
    min-block-size: 0;
  }
  .wf-name-row {
    padding: 12px 16px 0;
  }
  .wf-editor-wrap {
    padding: 0 16px 16px;
    flex: 1 1 auto;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
  }
  .dag-outer {
    margin: 12px 16px;
    flex: 0 0 auto;
    max-block-size: min(36dvh, 360px);
    overflow: auto;
    overscroll-behavior: contain;
    border-radius: 8px;
    background: var(--upwell);
    box-shadow: var(--upwellshadow);
    padding: 16px;
  }
  .wf-col-result {
    background: var(--uresult);
    border-inline-start: 1px solid var(--uline);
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
    background: var(--urun);
    border-inline-start: 1px solid var(--urunline);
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
  .wf-knob {
    position: absolute;
    inset-block-start: 50%;
    inset-inline-end: calc(var(--wf-run-w, 300px));
    translate: 50% -50%;
    z-index: 3;
    inline-size: 14px;
    block-size: 24px;
    border: 1px solid var(--urunline);
    border-radius: 7px;
    background: var(--urun);
    color: var(--ufg2);
    box-shadow: 0 2px 8px oklch(0% 0 none / 0.25);
    display: grid;
    place-items: center;
    cursor: pointer;
    padding: 0;
  }
  .wf-knob.closed {
    inset-inline-end: 0;
    translate: 0 -50%;
  }
  .wf-knob::after {
    content: '';
    position: absolute;
    inset: min(0px, calc((100% - 44px) / 2));
  }
  .wf-knob :global(.wf-knob-icon),
  .wf-knob :global(.lni) {
    transform: rotate(-90deg);
  }
  .wf-knob.closed :global(.lni) {
    transform: rotate(90deg);
  }
  @media (hover: hover) and (pointer: fine) {
    .wf-knob:hover {
      color: var(--ufg);
      border-color: var(--ufg3);
    }
  }
  @media (prefers-reduced-motion: no-preference) {
    .wf-knob {
      transition:
        color var(--duration-press) ease,
        border-color var(--duration-press) ease;
    }
  }
  .wf-probe-banner {
    margin: 0;
    padding: 8px 16px;
  }
  .wf-save-error {
    padding: 8px 16px;
    margin: 0;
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

  @container (max-width: 1099px) {
    .wf-workbench {
      grid-template-columns: minmax(300px, 1fr) minmax(0, 1.25fr);
    }
    .wf-col-probe {
      position: absolute;
      inset-block: 0;
      inset-inline-end: 0;
      inline-size: min(300px, 100%);
    }
    .wf-col-probe.drawer-closed {
      translate: 100% 0;
      visibility: hidden;
    }
    .wf-col-probe.drawer-open {
      translate: 0;
      visibility: visible;
    }
    @media (prefers-reduced-motion: no-preference) {
      .wf-col-probe {
        transition:
          translate var(--duration-panel) var(--ease-out),
          visibility var(--duration-panel) allow-discrete;
      }
    }
    .wf-knob {
      inset-inline-end: 0;
      translate: 0 -50%;
    }
    .wf-knob:not(.closed) {
      inset-inline-end: min(300px, 100%);
      translate: 50% -50%;
    }
  }

  @container (max-width: 760px) {
    .workflows-page {
      block-size: auto;
      overflow: visible;
    }
    .wf-bar {
      flex-wrap: wrap;
      row-gap: 8px;
      block-size: auto;
      padding-block: 8px;
    }
    .wf-workbench {
      grid-template-columns: 1fr;
    }
    .wf-col-body,
    .wf-result-pane,
    .wf-probe-body {
      overflow: visible;
    }
    .wf-col-probe,
    .wf-col-probe.drawer-open,
    .wf-col-probe.drawer-closed {
      position: static;
      translate: none;
      visibility: visible;
      inline-size: auto;
    }
    .wf-knob {
      display: none;
    }
    .wf-probe-foot {
      position: sticky;
      inset-block-end: 0;
    }
    .wf-json:global(.jsonbox),
    .wf-viewer-box,
    :global(.markdown-field.fill) {
      min-block-size: 40dvh;
    }
  }
</style>