<script lang="ts">
  import { Handle, Position, type Node, type NodeProps } from '@xyflow/svelte';
  import { ContextMenu } from 'bits-ui';
  import { Icon } from '$goldfin/lib/index.js';
  import type { GraphNodeCardData } from './graph-model.ts';

  let { data }: NodeProps<Node<GraphNodeCardData, 'graph'>> = $props();
  const icon = $derived(
    data.badge === 'LLM'
      ? 'plug'
      : data.badge.startsWith('Display #')
        ? 'panel'
        : data.badge === 'TOON → JSON'
          ? 'branch'
          : data.badge === 'Dataset'
            ? 'table'
            : 'file'
  );

  // Svelte Flow connects two clicked ports but leaves them out of the keyboard.
  function pressPort(event: KeyboardEvent & { currentTarget: HTMLElement }) {
    if (event.key !== 'Enter' && event.key !== ' ') return;
    event.preventDefault();
    event.stopPropagation();
    event.currentTarget.click();
  }
</script>

{#each Object.values(Position) as position (position)}
  <Handle
    id={position}
    type="source"
    {position}
    {...data.remove
      ? { tabindex: 0, 'aria-label': `${data.name} ${position} port`, onkeydown: pressPort }
      : {}}
  />
{/each}
{#if data.onstatus}
  <ContextMenu.Root>
    <ContextMenu.Trigger>
      {#snippet child({ props })}
        {@render face(props)}
      {/snippet}
    </ContextMenu.Trigger>
    <ContextMenu.Portal>
      <ContextMenu.Content class="dd-menu gf-menu node-status-menu">
        <ContextMenu.Item class="dd-opt" onSelect={() => data.onstatus?.(data.nodeId)}>
          <Icon name="info" size={14} /> View status
        </ContextMenu.Item>
      </ContextMenu.Content>
    </ContextMenu.Portal>
  </ContextMenu.Root>
{:else}
  {@render face({})}
{/if}

{#snippet face(attrs: Record<string, unknown>)}
  <button
    {...attrs}
    type="button"
    class="graph-node"
    class:selected={data.selected}
    aria-pressed={data.onchoosefile ? undefined : data.selected}
    title={data.name}
    aria-label={data.onchoosefile ? data.label + ', Choose file' : data.label}
    onclick={data.onchoosefile ?? (() => data.onselect(data.nodeId))}
  >
    <span
      class="node-icon"
      class:transform={icon === 'branch'}
      class:display={icon === 'panel'}
      class:llm={icon === 'plug'}
    >
      <Icon name={icon} size={16} />
    </span>
    <span class="graph-node-kind">{data.badge} {data.detail}</span>
    <span class="graph-node-name">{data.name}</span>
    {#if data.dataset}
      <!-- Two parts, so a long name is cut short and the count stays in view. -->
      <span class="graph-node-dataset" title={data.dataset.name + ' · ' + data.dataset.count}>
        <span>{data.dataset.name}</span><span>{' · ' + data.dataset.count}</span>
      </span>
    {/if}
    {#if data.outcome}
      <span class="graph-node-status" data-tone={data.outcome.tone}>{data.outcome.text}</span>
    {:else if data.onchoosefile}
      <span class="graph-node-status">Choose file</span>
    {:else if data.remove}
      <span class="graph-node-status">Unchecked</span>
    {/if}
  </button>
{/snippet}
{#if data.remove}
  <button
    type="button"
    class="trash nodrag nopan"
    aria-label={'Delete ' + data.name}
    title="Delete node"
    onclick={data.remove}
  >
    <Icon name="trash" size={13} />
  </button>
{/if}
<style>
  :global(.gf-menu.dd-menu.node-status-menu) {
    min-inline-size: 0;
    inline-size: max-content;
    padding: 3px;
  }
  :global(.node-status-menu .dd-opt) {
    padding: 5px 8px;
    gap: 5px;
    font-size: 12px;
  }
  .graph-node {
    display: grid;
    grid-template-columns: 28px minmax(0, 1fr);
    column-gap: 9px;
    align-content: center;
    row-gap: 2px;
    width: 100%;
    height: 100%;
    padding: 7px 12px;
    border: 1px solid var(--ufg3);
    border-radius: 10px;
    background: var(--uhead);
    color: var(--ufg);
    text-align: start;
    cursor: pointer;
  }
  .graph-node.selected {
    border-color: var(--key);
    box-shadow: 0 0 0 3px color-mix(in oklch, var(--key) 18%, transparent);
  }
  span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .node-icon {
    display: grid;
    place-items: center;
    grid-row: 1 / span 3;
    align-self: center;
    height: 28px;
    color: var(--key);
    background: color-mix(in oklch, currentColor 12%, transparent);
    border-radius: 7px;
  }
  .node-icon.transform {
    color: var(--warn);
  }
  .node-icon.display {
    color: var(--ok);
  }
  .node-icon.llm {
    color: color-mix(in oklch, var(--key) 65%, var(--bad));
  }
  .graph-node-name {
    font: 600 13px/18px var(--font-ui);
  }
  .graph-node:has(.graph-node-dataset) .node-icon {
    grid-row-end: span 4;
  }
  .graph-node-dataset {
    display: flex;
    font: 500 11px/15px var(--font-ui);
    color: var(--ufg2);
  }
  .graph-node-dataset span + span {
    flex: none;
    white-space: pre;
  }
  .graph-node-kind,
  .graph-node-status {
    font: 500 11px/15px var(--font-ui);
    color: var(--ufg3);
  }
  .graph-node-kind {
    padding-inline-end: 12px;
  }
  .trash {
    position: absolute;
    inset-inline-end: 4px;
    inset-block-start: 3px;
    inline-size: 24px;
    block-size: 24px;
    padding: 0;
    color: var(--ufg3);
    background: transparent;
    border: none;
    cursor: pointer;
  }
  .trash:focus-visible,
  [data-tone='bad'] {
    color: var(--bad);
  }
  @media (hover: hover) and (pointer: fine) {
    .trash:hover {
      color: var(--bad);
    }
  }
  [data-tone='ok'] {
    color: var(--ok);
  }
  [data-tone='warn'] {
    color: var(--warn);
  }
  :global(.svelte-flow__node-graph .svelte-flow__handle) {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    background: var(--key);
    border: 2px solid var(--uhead);
  }
  :global(.svelte-flow__node-graph .svelte-flow__handle::before) {
    content: '';
    position: absolute;
    inset: -6px;
  }
</style>
