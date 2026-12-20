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

  const MIN_BODY = 120;
  let article = $state<HTMLElement>();
  let bodyHeight = $state(0);
  let size = $state<number | null>(null); // the user's chosen height; null follows the content
  let drag: { y: number; start: number; room: number } | null = null;

  // The article is capped to the Result column, so room is what the body may still gain.
  function startResize(event: PointerEvent) {
    if (!article) return;
    const cap = parseFloat(getComputedStyle(article).maxHeight);
    drag = {
      y: event.clientY,
      start: bodyHeight,
      room: Number.isFinite(cap) ? Math.max(0, cap - article.offsetHeight) : Infinity
    };
    (event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
  }

  function resize(event: PointerEvent) {
    if (!drag) return;
    const max = drag.start + drag.room;
    size = Math.max(MIN_BODY, Math.min(max, drag.start + event.clientY - drag.y));
  }

  function resizeKey(event: KeyboardEvent) {
    const step = { ArrowUp: -48, ArrowDown: 48 }[event.key];
    if (!step) return;
    event.preventDefault();
    size = Math.max(MIN_BODY, bodyHeight + step);
  }

  function changeView(next: string) {
    if (next === 'text') {
      current = -1;
      collapsed = false;
    }
    view = next;
  }
</script>

<article bind:this={article}>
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
  {:else}
    <div
      class="body"
      style:block-size={size === null ? undefined : size + 'px'}
      bind:clientHeight={bodyHeight}
    >
      {#if parsed?.kind === 'json' && view !== 'text'}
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
        <pre role="region" aria-label={`${display.name} output`} tabindex="0">{item.text ??
            ''}</pre>
      {/if}
    </div>
    <div
      class="grip"
      role="separator"
      aria-orientation="horizontal"
      aria-label={`Resize ${display.name} output`}
      aria-valuemin={MIN_BODY}
      aria-valuenow={Math.round(bodyHeight)}
      tabindex="0"
      title="Drag or use the arrow keys to resize. Double-click to fit the content."
      onpointerdown={startResize}
      onpointermove={resize}
      onpointerup={() => (drag = null)}
      onpointercancel={() => (drag = null)}
      onkeydown={resizeKey}
      ondblclick={() => (size = null)}
    >
      <span></span>
    </div>
  {/if}
</article>

<style>
  /* Capped to the Result column's available height (a size container in the editor). */
  article {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 8px;
    max-block-size: 100cqh;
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
  .body {
    flex: 0 1 auto;
    display: flex;
    flex-direction: column;
    min-block-size: 120px;
  }
  pre {
    margin: 0;
    flex: 0 1 auto;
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
  .grip {
    flex: none;
    display: grid;
    place-items: center;
    block-size: 14px;
    margin-block-start: -4px;
    touch-action: none;
    user-select: none;
    cursor: ns-resize;
  }
  .grip span {
    inline-size: 44px;
    block-size: 4px;
    border-radius: 4px;
    background: var(--ufg3);
  }
  .grip:is(:focus-visible, :active) span {
    background: var(--key);
  }
  @media (hover: hover) and (pointer: fine) {
    .grip:hover span {
      background: var(--key);
    }
  }
</style>
