<script lang="ts">
  import { Button, JSONViewer, Pill, SegmentedControl } from '$goldfin/lib/index.js';
  import type { WorkflowNodeDraft, WorkflowProbeNode } from './api.ts';
  import { nullLineIndexesFromValue, parseOutput, stopReasonLabel } from './probe-view.ts';

  const { display, item }: { display: WorkflowNodeDraft; item: WorkflowProbeNode | undefined } =
    $props();
  const parsed = $derived(
    item?.status === 'completed' && item.text ? parseOutput(item.text) : null
  );
  let view = $state('formatted');
  const nullLines = $derived(parsed?.kind === 'json' ? nullLineIndexesFromValue(parsed.value) : []);
  let current = $state(-1);
  let collapsed = $state(false);
  let viewer = $state<{ collapseAll: () => void; expandAll: () => void }>();

  function toggleFold() {
    if (!viewer) return;
    if (collapsed) viewer.expandAll();
    else viewer.collapseAll();
    collapsed = !collapsed;
    current = -1;
  }

  function changeView(next: string) {
    if (next === 'text') {
      current = -1;
      collapsed = false;
    }
    view = next;
  }
</script>

<article>
  <header>
    <h3>#{display.displayId} · {display.name}</h3>
    {#if item?.status === 'incomplete'}
      <Pill variant="running-pill">Stopped · {stopReasonLabel(item.stopReason ?? '')}</Pill>
    {:else if parsed?.kind === 'json'}
      {#if view !== 'text' && nullLines.length}
        <Button
          variant="text"
          size="small"
          title="Jump to the next null value"
          onclick={() => (current = (current + 1) % nullLines.length)}
        >
          {nullLines.length} missing · {current < 0 ? 'next' : `${current + 1}/${nullLines.length}`}
        </Button>
      {/if}
      {#if view === 'formatted' && parsed.pretty.includes('\n    ')}
        <Button variant="text" size="small" onclick={toggleFold}>
          {collapsed ? 'Expand all' : 'Collapse all'}
        </Button>
      {/if}
      <SegmentedControl
        label={`${display.name} view`}
        bind:value={() => view, changeView}
        items={[
          { value: 'formatted', label: 'Formatted' },
          { value: 'json', label: 'JSON' },
          { value: 'text', label: 'Text' }
        ]}
      />
    {/if}
  </header>
  {#if !item}
    <p class="note">Not reached</p>
  {:else if parsed?.kind === 'json' && view !== 'text'}
    <JSONViewer
      bind:this={viewer}
      activeLine={nullLines[current] ?? null}
      label={`${display.name} output`}
      value={parsed.value}
      view={view === 'json' ? 'json' : 'formatted'}
      clampStrings={110}
    />
  {:else}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (The scroll region needs keyboard access.) -->
    <pre role="region" aria-label={`${display.name} output`} tabindex="0">{item.text ?? ''}</pre>
  {/if}
</article>

<style>
  article {
    flex: none;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
  }
  header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
  }
  h3 {
    margin: 0;
    margin-inline-end: auto;
    font: 700 13px var(--font-ui);
    color: var(--ufg);
    overflow-wrap: anywhere;
  }
  pre {
    margin: 0;
    max-block-size: 320px;
    overflow: auto;
    overscroll-behavior: contain;
    border: 1px solid var(--uoutline);
    border-radius: 10px;
    background: var(--uout);
    padding: 10px 16px;
    font: 400 12.5px/1.7 var(--font-mono);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
</style>
