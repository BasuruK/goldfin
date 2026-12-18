<script lang="ts">
  import { onDestroy } from 'svelte';
  import { Button, SegmentedControl } from '$goldfin/lib/index.js';
  import type { WorkflowProbeNode } from './api.ts';
  import { formatCost, formatDuration, formatTokens } from './probe-view.ts';

  let {
    nodes,
    busy,
    selected,
    onselect,
    costFor
  }: {
    nodes: WorkflowProbeNode[];
    busy: boolean;
    selected: string | null;
    onselect: (id: string) => void;
    costFor: (node: WorkflowProbeNode) => number | null;
  } = $props();

  const timelineId = $props.id();
  const speeds = ['0.5', '1', '2'].map((value) => ({ value, label: value + 'x' }));
  let speed = $state('1');
  let playing = $state(false);
  let position = $state<number | null>(null);
  const action = $derived(
    playing ? 'Pause timeline' : position === null ? 'Replay timeline' : 'Resume timeline'
  );
  let frame = 0;
  let width = $state(0);
  let hover = $state<string | null>(null);

  // Probe durations are sequential. The browser's upload and round trip are outside this scale.
  const timing = $derived.by(() => {
    let total = 0;
    const rows = nodes.map((node) => {
      const start = total;
      total += node.durationMs;
      return { node, start, end: total };
    });
    return { rows, total };
  });
  const cursor = $derived(position ?? timing.total);
  const ticks = $derived.by(() => {
    const target = timing.total / Math.max(2, Math.floor(width / 88));
    const unit = 10 ** Math.floor(Math.log10(Math.max(1, target)));
    const step = ([1, 2, 5, 10].find((n) => n * unit >= target) ?? 10) * unit;
    return Array.from({ length: Math.max(1, Math.ceil(timing.total / step)) }, (_, i) => i * step);
  });

  function percent(ms: number) {
    return (100 * ms) / (timing.total || 1) + '%';
  }

  function timestamp(ms: number) {
    return timing.total < 1000 ? Math.round(ms) + 'ms' : Number((ms / 1000).toFixed(2)) + 's';
  }

  function replay() {
    cancelAnimationFrame(frame);
    playing = !playing;
    if (!playing) return;
    position ??= 0;
    let previous = performance.now();
    function advance(now: number) {
      const next = (position ?? 0) + Math.max(0, now - previous) * Number(speed);
      previous = now;
      if (next >= timing.total) {
        playing = false;
        position = null;
        return;
      }
      position = next;
      frame = requestAnimationFrame(advance);
    }
    frame = requestAnimationFrame(advance);
  }

  onDestroy(() => cancelAnimationFrame(frame));
</script>

<div class="timing" role="group" aria-label="Node execution timeline">
  {#if busy}
    <p role="status">Running Probe. Timings will appear when it finishes.</p>
  {:else if !nodes.length}
    <p>Run a Probe to see node timings.</p>
  {:else}
    <div class="chart">
      <div class="tools">
        <div class="legend">
          <span><i></i>OCR</span>
          <span><i class="model"></i>LLM</span>
          <span><i class="operation"></i>Operation</span>
          <span><i class="hatch"></i>Before start</span>
        </div>
        <div class="playback">
          <Button
            class="icon"
            aria-label={action}
            title={action}
            disabled={!timing.total}
            onclick={replay}
          >
            <svg
              width="16"
              height="16"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="1.8"
              fill="none"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <path
                d={playing
                  ? 'M8 5v14M16 5v14'
                  : position === null
                    ? 'M21 4v6h-6 M21 10a9 9 0 1 0 0 5'
                    : 'M6 4v16l14-8z'}
              />
            </svg>
          </Button>
          <SegmentedControl label="Replay speed" items={speeds} bind:value={speed} />
        </div>
      </div>
      <div class="plot" bind:clientWidth={width}>
        {#each ticks as time (time)}
          <span class="tick" style:inset-inline-start={percent(time)}>
            <span>{timestamp(time)}</span>
          </span>
        {/each}
        {#each timing.rows as { node, start, end }, index (node.nodeId)}
          {@const tooltipId = `${timelineId}-node-${index}`}
          {@const range = formatDuration(start) + ' – ' + formatDuration(end)}
          {@const cost = costFor(node)}
          {@const operation =
            node.kind === 'toon-json' || node.kind === 'display' || node.kind === 'file'}
          <div
            class="lane"
            class:operation
            class:model={node.kind === 'llm'}
            data-status={node.status}
            style:--start={percent(start)}
            style:--length={percent(node.durationMs)}
            style:--finish={percent(end)}
          >
            <button
              type="button"
              class="row"
              aria-pressed={selected === node.nodeId}
              aria-describedby={tooltipId}
              aria-label={node.nodeName +
                ', ' +
                node.status +
                ', ' +
                formatDuration(node.durationMs) +
                ', ' +
                range}
              onclick={() => onselect(node.nodeId)}
              onpointerenter={() => (hover = node.nodeId)}
              onpointerleave={() => (hover = null)}
              onfocus={() => (hover = node.nodeId)}
              onblur={() => (hover = null)}
              onkeydown={(event) => {
                if (event.key === 'Escape') hover = null;
              }}
            >
              <span class="name">{node.nodeName || node.nodeId}</span>
              {#if start > 0}<span class="before hatch"></span>{/if}
              <span class="bar">
                {node.status === 'failed'
                  ? '× Failed'
                  : node.status === 'incomplete'
                    ? 'Incomplete'
                    : node.nodeName}
              </span>
              <span class="duration">
                {#if node.status === 'failed'}×&nbsp;{:else if node.status === 'incomplete'}…&nbsp;{/if}{formatDuration(
                  node.durationMs
                )}
              </span>
            </button>
            {#if index < timing.rows.length - 1}<span class="joint"></span>{/if}
            <div
              id={tooltipId}
              class="detail"
              hidden={hover !== node.nodeId}
              role="tooltip"
              class:above={index >= 2}
              style:--mid={percent((start + end) / 2)}
            >
              <div><strong>{node.nodeName || node.nodeId}</strong><span>{node.status}</span></div>
              <p>{node.modelId || node.kind} · {timestamp(start)} – {timestamp(end)}</p>
              {#if node.error || node.stopReason}<p>{node.error || node.stopReason}</p>{/if}
              <footer>
                <span>{formatDuration(node.durationMs)}</span>
                {#if node.usage?.totalTokens != null}<span>
                    {formatTokens(node.usage.totalTokens)} tokens
                  </span>{/if}
                {#if cost !== null}<span>Est. {formatCost(cost)}</span>{/if}
              </footer>
            </div>
          </div>
        {/each}
        <div
          class="cursor"
          class:nearStart={cursor < timing.total / 2}
          style:inset-inline-start={percent(cursor)}
        >
          <span>{timestamp(cursor)}</span>
        </div>
      </div>
    </div>
  {/if}
</div>

<style>
  .timing {
    block-size: 100%;
    overflow: auto;
    padding: 12px;
    color: var(--ufg3);
    container-type: inline-size;
  }
  .chart {
    --names: clamp(86px, 19cqi, 160px);
    --tail: 76px;
    --grid: color-mix(in oklch, var(--uline) 55%, transparent);
    --ink: var(--key);
    padding: 18px 16px 44px;
    background: var(--uhead);
    border: 1px solid var(--uline);
    border-radius: 18px;
    font: 12px var(--font-ui);
    font-variant-numeric: tabular-nums;
  }
  .tools,
  .legend,
  .legend span,
  .playback,
  .detail div,
  footer {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
  }
  .tools {
    justify-content: flex-end;
    gap: 16px;
    margin-block-end: 22px;
  }
  .legend span {
    gap: 6px;
  }
  .legend i {
    inline-size: 16px;
    block-size: 10px;
    border-radius: 3px;
    background-color: var(--ink);
  }
  .model {
    --ink: light-dark(#872396, #e58feb);
  }
  .operation {
    --ink: var(--ok);
  }
  .hatch {
    background: repeating-linear-gradient(135deg, transparent 0 3px, var(--ufg3) 3px 4px);
    opacity: 0.55;
    border: 1px solid var(--ufg3);
  }
  .legend .hatch {
    background-color: transparent;
  }
  .plot {
    position: relative;
    margin-inline: var(--names) var(--tail);
  }
  .tick,
  .cursor {
    position: absolute;
    inset-block: 0;
    inline-size: 1px;
    background: var(--grid);
    pointer-events: none;
  }
  .tick span {
    position: absolute;
    inset-block-start: calc(100% + 10px);
    translate: -50% 0;
    white-space: nowrap;
  }
  .lane {
    position: relative;
    block-size: 40px;
  }
  .lane + .lane::before {
    content: '';
    position: absolute;
    inset-inline: calc(-1 * var(--names)) calc(-1 * var(--tail));
    block-size: 1px;
    background: var(--grid);
  }
  .row {
    position: absolute;
    inset: 0;
    background: transparent;
    border: 0;
    padding: 0;
    color: var(--ufg2);
    cursor: pointer;
    font: inherit;
    text-align: start;
  }
  .name,
  .duration,
  .bar,
  .before {
    position: absolute;
    inset-block-start: 50%;
    translate: 0 -50%;
    white-space: nowrap;
    text-overflow: ellipsis;
    overflow: clip;
  }
  .name {
    inset-inline-end: 100%;
    inline-size: var(--names);
    padding-inline-end: 10px;
  }
  .duration {
    inset-inline-start: 100%;
    inline-size: var(--tail);
    text-align: end;
    color: var(--ufg3);
  }
  .bar,
  .before {
    block-size: 17px;
    border-radius: 4px;
  }
  .before {
    inset-inline-start: 0;
    inline-size: max(0px, var(--start) - 3px);
    opacity: 0.32;
  }
  .bar {
    inset-inline-start: min(var(--start), 100% - 3px);
    inline-size: max(3px, var(--length));
    background: var(--ink);
    color: var(--uprimfg);
    text-indent: 6px;
    line-height: 17px;
    font-weight: 500;
  }
  .row[aria-pressed='true'] .name {
    color: var(--ufg);
    font-weight: 600;
  }
  .row:focus-visible .bar {
    outline: 2px solid var(--ufg);
    outline-offset: 2px;
  }
  @media (hover: hover) and (pointer: fine) {
    .row:hover .bar {
      filter: brightness(1.1);
    }
  }
  [data-status='failed'] {
    --ink: var(--bad);
  }
  [data-status='incomplete'] {
    --ink: var(--warn);
  }
  [data-status='failed'] .duration,
  [data-status='incomplete'] .duration {
    color: var(--ink);
  }
  [data-status='failed'] .bar {
    background: color-mix(in oklch, var(--bad) 16%, var(--uhead));
    color: var(--bad);
    box-shadow: inset 0 0 0 1px var(--bad);
  }
  [data-status='failed'] .name {
    color: var(--bad);
  }
  .joint {
    position: absolute;
    inset-inline-start: var(--finish);
    inset-block-start: calc(50% + 9px);
    block-size: 22px;
    border-inline-start: 1px dashed var(--ink);
    pointer-events: none;
  }
  .joint::before,
  .cursor::before {
    content: '';
    position: absolute;
    inline-size: 7px;
    block-size: 7px;
    border-radius: 50%;
    translate: -50% -50%;
    background: var(--ufg);
    box-shadow: 0 0 0 2px var(--uhead);
  }
  .cursor {
    inline-size: 1.5px;
    background: var(--key);
  }
  .cursor::before {
    background: var(--key);
    inline-size: 9px;
    block-size: 9px;
  }
  .cursor span {
    position: absolute;
    inset-block-start: calc(100% + 6px);
    inset-inline-start: 6px;
    padding: 3px 6px;
    color: var(--key);
    background: var(--uhl);
    border-radius: 6px;
    font-weight: 600;
  }
  .detail {
    position: absolute;
    z-index: 2;
    inset-inline-start: clamp(
      calc(-1 * var(--names)),
      var(--mid) - 108px,
      100% + var(--tail) - min(244px, 100cqi - 56px)
    );
    inset-block-start: calc(100% - 4px);
    inline-size: min(244px, 100cqi - 56px);
    background: var(--umenu);
    border: 1px solid var(--uline);
    border-radius: 12px;
    padding: 13px;
    box-shadow: 0 6px 24px oklch(0% 0 none / 0.16);
    overflow-wrap: anywhere;
    pointer-events: none;
  }
  .above {
    inset-block: auto calc(100% - 4px);
  }
  .detail div {
    justify-content: space-between;
  }
  strong {
    color: var(--ufg);
    font-size: 13px;
  }
  .detail p {
    margin-block: 8px;
    color: var(--ufg2);
    display: -webkit-box;
    line-clamp: 3;
    -webkit-line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: clip;
  }
  @container (width < 480px) {
    .chart {
      --names: 0%;
      --tail: 0%;
      padding-inline: 12px;
    }
    .lane {
      block-size: 60px;
    }
    .name,
    .duration {
      inset-block-start: 12px;
      inline-size: 50%;
      padding-inline-end: 6px;
    }
    .name {
      inset-inline-start: 0;
    }
    .duration {
      inset-inline-start: 50%;
    }
    .bar,
    .before {
      inset-block-start: 38px;
    }
    .joint {
      display: none;
    }
    .cursor span {
      inset-block-start: calc(100% + 4px);
      inset-inline-start: 0;
      translate: -100% 0;
    }
    .nearStart span {
      translate: 0;
    }
    .tools {
      justify-content: start;
    }
  }
</style>
