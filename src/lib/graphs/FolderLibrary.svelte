<script lang="ts">
  import { onDestroy, onMount, tick, untrack } from 'svelte';
  import { goto } from '$app/navigation';
  import {
    Button,
    ConfirmDialog,
    Dialog,
    Icon,
    Input,
    Section,
    Select
  } from '$goldfin/lib/index.js';
  import FolderNodePreview from '#lib/graphs/FolderNodePreview.svelte';
  import WorkflowNodeMap from './WorkflowNodeMap.svelte';
  import {
    DEFAULT_FOLDER_COLORS,
    formatUpdatedAt,
    graphNameError,
    type SavedWorkflow
  } from '#lib/graphs/api.ts';
  import { messageFor } from '#lib/request-core.ts';
  import { createFolderStore } from './store.svelte.js';

  let { workflows = false }: { workflows?: boolean } = $props();
  const { kind, graphStore, loadGraphList, createGraph, updateGraph, deleteGraph } =
    createFolderStore(untrack(() => workflows));
  const editorLink = (id: string) =>
    `/${workflows ? 'workflows' : 'graphs'}/editor/?id=${encodeURIComponent(id)}`;
  let disposed = false;

  let createOpen = $state(false);
  // The folder whose sheets are spread, by pointer hover or keyboard focus.
  // Hover and focus open a folder independently, so losing one keeps it open while the other holds.
  let hoveredGraphId = $state<string | null>(null);
  let focusedGraphId = $state<string | null>(null);
  let renameDraft = $state<{
    id: string;
    name: string;
    color: string;
    saving: boolean;
    error: string;
  } | null>(null);
  let renameInput = $state<HTMLInputElement>();

  const folderColor = (graph: SavedWorkflow, index: number) =>
    graph.color ??
    DEFAULT_FOLDER_COLORS[index % DEFAULT_FOLDER_COLORS.length] ??
    DEFAULT_FOLDER_COLORS[0];

  // Only what changed, so an untouched default colour is never saved as a pick.
  const changes = (
    next: { name: string; color: string },
    previous: { name: string; color: string }
  ) => ({
    ...(next.name === previous.name ? {} : { name: next.name }),
    ...(next.color === previous.color ? {} : { color: next.color })
  });

  onMount(() => {
    void loadGraphList();
  });

  onDestroy(() => {
    renameDraft = null;
    disposed = true;
  });

  async function createAndOpen(): Promise<void> {
    const id = await createGraph();
    if (!id || disposed || !createOpen) return;
    createOpen = false;
    await goto(editorLink(id));
  }

  async function startRename(id: string, name: string, color: string): Promise<void> {
    if (renameDraft?.saving) return;
    renameDraft = { id, name, color, saving: false, error: '' };
    await tick();
    renameInput?.focus();
    renameInput?.select();
  }

  async function closeRename(id: string): Promise<void> {
    renameDraft = null;
    await tick();
    document.getElementById(`rename-graph-${id}`)?.focus();
  }

  async function saveRename(previous: { name: string; color: string }): Promise<void> {
    const draft = renameDraft;
    if (!draft || draft.saving) return;
    const name = draft.name.trim();
    draft.error = graphNameError(name, kind) ?? '';
    if (draft.error) return;
    const patch = changes({ name, color: draft.color }, previous);
    if (!Object.keys(patch).length) {
      await closeRename(draft.id);
      return;
    }
    draft.saving = true;
    try {
      await updateGraph(draft.id, patch);
      if (renameDraft === draft) await closeRename(draft.id);
    } catch (error) {
      if (renameDraft !== draft) return;
      draft.saving = false;
      draft.error = messageFor(error, `Could not save the ${kind}. Try again.`);
    }
  }
</script>

<svelte:head>
  <title>{kind}s · Goldfin</title>
</svelte:head>

<div class="graphs-page">
  <header class="graphs-head">
    <div>
      <h1 class="page-title">{kind}s</h1>
      <p class="page-lead">
        {workflows
          ? 'Run a Probe on a Document using a linked Node Graph.'
          : 'Build the OCR and LLM connections a Workflow runs.'}
      </p>
    </div>
    <Dialog
      bind:open={createOpen}
      trigger={workflows ? 'New workflow' : 'New node graph'}
      title={`New ${kind}`}
      description={workflows
        ? 'Choose a Node Graph. Later edits to it apply to this Workflow.'
        : 'Name the graph. You can add nodes to it next.'}
    >
      <Input
        label={`${kind} name`}
        maxlength={80}
        required
        bind:value={graphStore.nameDraft}
        disabled={graphStore.creating}
      />
      {#if workflows}
        {#if graphStore.listState === 'loaded' && !graphStore.graphOptions.length}
          <p class="note"><a href="/graphs/">Create a Node Graph</a> before saving a Workflow.</p>
        {:else}
          <Select
            label="Node Graph"
            placeholder="Choose a Node Graph"
            items={graphStore.graphOptions}
            bind:value={graphStore.graphId}
            disabled={graphStore.creating}
          />
        {/if}
      {/if}
      {#if graphStore.createError}
        <p class="note error" role="alert">{graphStore.createError}</p>
      {/if}
      {#snippet actions()}
        <Button
          type="button"
          class="primary"
          disabled={graphStore.creating || (workflows && !graphStore.graphId)}
          onclick={() => void createAndOpen()}
        >
          {graphStore.creating ? 'Creating…' : 'Create'}
        </Button>
      {/snippet}
    </Dialog>
  </header>

  {#if graphStore.deleteError}
    <p class="note error" role="alert">{graphStore.deleteError}</p>
  {/if}

  {#if graphStore.listState === 'loading' || graphStore.listState === 'idle'}
    <Section title={kind + 's'} id="graphs-loading">
      <p class="note" role="status">Loading {kind}s…</p>
    </Section>
  {:else if graphStore.listState === 'failed'}
    <Section title={kind + 's unavailable'} id="graphs-failed">
      <p class="note" role="alert">{graphStore.listError}</p>
      <Button type="button" onclick={() => void loadGraphList()}>Retry</Button>
    </Section>
  {:else if graphStore.graphs.length === 0}
    <Section title={workflows ? 'No workflows yet' : 'No node graphs yet'} id="graphs-empty">
      <p class="note">
        {workflows
          ? 'Create a Workflow to run a saved Node Graph.'
          : 'Create a Node Graph to start wiring nodes together.'}
      </p>
    </Section>
  {:else}
    <ul class="graph-list">
      {#each graphStore.graphs as graph, index (graph.id)}
        {@const open = hoveredGraphId === graph.id || focusedGraphId === graph.id}
        <li
          class="graph-folder"
          style:--folder-color={renameDraft?.id === graph.id
            ? renameDraft.color
            : folderColor(graph, index)}
        >
          <div
            class="folder-card"
            role="group"
            aria-label={graph.name}
            onpointerenter={() => (hoveredGraphId = graph.id)}
            onpointerleave={() => (hoveredGraphId = null)}
            onfocusin={() => (focusedGraphId = graph.id)}
            onfocusout={(event) => {
              if (!event.currentTarget.contains(event.relatedTarget as Node | null))
                focusedGraphId = null;
            }}
          >
            <a class="folder-link" href={editorLink(graph.id)} aria-label={graph.name}></a>
            {#if workflows}
              <WorkflowNodeMap {graph} {open} />
            {:else}
              <FolderNodePreview nodes={graph.nodes} {open} />
            {/if}
            <div class="folder-front">
              <div class="folder-panel" aria-hidden="true">
                <span class="folder-rim"></span>
              </div>
              {#if renameDraft?.id === graph.id}
                <form
                  class="folder-rename"
                  onsubmit={(event) => {
                    event.preventDefault();
                    void saveRename({ name: graph.name, color: folderColor(graph, index) });
                  }}
                >
                  <input
                    bind:this={renameInput}
                    bind:value={renameDraft.name}
                    aria-label={`${kind} name`}
                    aria-invalid={Boolean(renameDraft.error)}
                    aria-describedby={renameDraft.error ? `rename-error-${graph.id}` : undefined}
                    readonly={renameDraft.saving}
                    onkeydown={(event) => {
                      if (event.key !== 'Escape' || renameDraft?.saving) return;
                      event.stopPropagation();
                      void closeRename(graph.id);
                    }}
                  />
                  <input
                    class="folder-color-input"
                    type="color"
                    bind:value={renameDraft.color}
                    aria-label="Folder color"
                    disabled={renameDraft.saving}
                  />
                  <Button
                    type="submit"
                    class="icon"
                    aria-label="Save"
                    disabled={renameDraft.saving}
                  >
                    <Icon name="check" size={14} />
                  </Button>
                  <Button
                    type="button"
                    class="icon"
                    aria-label="Cancel"
                    disabled={renameDraft.saving}
                    onclick={() => void closeRename(graph.id)}
                  >
                    <Icon name="close" size={14} />
                  </Button>
                </form>
                {#if renameDraft.error}
                  <p id={`rename-error-${graph.id}`} class="folder-rename-error" role="alert">
                    {renameDraft.error}
                  </p>
                {/if}
              {:else}
                <span class="folder-name">
                  {graph.name}
                  <button
                    id={`rename-graph-${graph.id}`}
                    class="folder-edit"
                    type="button"
                    aria-label={`Edit ${graph.name}`}
                    title="Edit name and color"
                    onclick={() =>
                      void startRename(graph.id, graph.name, folderColor(graph, index))}
                  >
                    <Icon name="edit" size={9} />
                  </button>
                </span>
              {/if}
              <span>{graph.nodes.length} {graph.nodes.length === 1 ? 'node' : 'nodes'}</span>
            </div>
            <div class="folder-delete">
              <ConfirmDialog
                iconTrigger
                tone="bad"
                icon="trash"
                trigger={`Delete ${graph.name}`}
                title={`Delete this ${kind}?`}
                description={workflows
                  ? 'This removes the Workflow. The linked Node Graph stays.'
                  : 'This removes the saved Node Graph. Connectors and Prompts stay.'}
                action="Delete"
                onConfirm={() => deleteGraph(graph.id)}
              />
            </div>
          </div>
          {#if graph.graphName}<span class="folder-meta">{graph.graphName}</span>{/if}
          <time class="folder-meta" datetime={graph.updatedAt}>
            {formatUpdatedAt(graph.updatedAt)}
          </time>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .graphs-page {
    display: grid;
    gap: 16px;
    padding-block-start: clamp(12px, 3vw, 40px);
  }

  .graphs-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    margin-block-end: 4px;
  }

  .graph-list {
    list-style: none;
    margin: 0;
    /* Leave room above each row for the sheets that pop out on hover. */
    padding: 24px 0 0;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 210px), 1fr));
    gap: 48px 18px;
  }

  .graph-folder {
    /* Every folder shade comes from the one colour the operator picked, or its list default. */
    --folder-top: oklch(from var(--folder-color) 79% calc(c * 0.7) h);
    --folder-base: oklch(from var(--folder-color) 49% c h);
    --folder-front: oklch(from var(--folder-color) 67% calc(c * 0.95) h / 0.38);
    --folder-foot: oklch(from var(--folder-color) 39% calc(c * 0.88) h / 0.76);
    min-inline-size: 0;
    max-inline-size: 250px;
  }

  .folder-card {
    --folder-radius: 20px;
    position: relative;
    isolation: isolate;
    display: grid;
    grid-template-rows: 1fr auto;
    align-items: end;
    min-block-size: 206px;
    border-radius: var(--folder-radius);
    background: linear-gradient(160deg, var(--folder-top), var(--folder-base) 78%);
  }

  .folder-link {
    position: absolute;
    inset: 0;
    z-index: 2;
  }

  .folder-card:has(.folder-link:focus-visible) {
    outline: 2px solid var(--ufg);
    outline-offset: 3px;
  }

  .folder-panel,
  .folder-rim::before {
    --edge-offset: 0px;
    --folder-edge:
      0 calc(8px + var(--edge-offset)), 3px calc(3px + var(--edge-offset)), 8px var(--edge-offset),
      calc(42% - 4px) var(--edge-offset), 42% calc(3px + var(--edge-offset)),
      calc(42% + 14px) calc(17px + var(--edge-offset)),
      calc(42% + 20px) calc(20px + var(--edge-offset)),
      calc(100% - 8px) calc(20px + var(--edge-offset)),
      calc(100% - 3px) calc(23px + var(--edge-offset)), 100% calc(28px + var(--edge-offset));
  }

  .folder-front {
    position: relative;
    z-index: 2;
    display: grid;
    align-content: end;
    min-block-size: 106px;
    gap: 4px;
    margin-block-start: -66px;
    padding: 30px 16px 30px;
    text-align: center;
    color: oklch(100% 0 none);
    pointer-events: none;
  }

  .folder-panel {
    --folder-shape: polygon(var(--folder-edge), 100% 100%, 0 100%);
    position: absolute;
    inset: -15% 0 0;
    z-index: -1;
    transform-origin: center bottom;
  }

  .folder-panel::before,
  .folder-panel::after,
  .folder-rim {
    position: absolute;
    inset: 0;
    border-end-start-radius: var(--folder-radius);
    border-end-end-radius: var(--folder-radius);
    clip-path: var(--folder-shape);
    pointer-events: none;
  }

  .folder-panel::before {
    content: '';
    z-index: -2;
    background: linear-gradient(155deg, var(--folder-front), var(--folder-foot) 82%);
  }

  .folder-panel::after {
    content: '';
    z-index: -3;
    backdrop-filter: blur(8px);
    /* Feather the blur separately so the lip stays sharp without a blur seam. */
    mask-image: linear-gradient(to bottom, transparent 21px, black 41px);
  }

  .folder-rim {
    z-index: -1;
    filter: drop-shadow(0 1px 1.7px oklch(100% 0 none / 0.72));
  }

  .folder-rim::before {
    /* Draw the reverse of the contour 1px lower, then clip it to the front. */
    --edge-offset: 4px;
    content: '';
    position: absolute;
    inset: -3px 0 0;
    clip-path: polygon(var(--folder-edge), 100% 0, 0 0);
    background: linear-gradient(105deg, oklch(100% 0 none / 0.7), oklch(100% 0 none / 0.23));
  }

  .folder-front .folder-name {
    position: relative;
    justify-self: center;
    max-inline-size: 100%;
    color: inherit;
    text-align: center;
    overflow-wrap: anywhere;
    font: 700 16px/1.2 var(--font-ui);
  }

  .folder-edit {
    position: absolute;
    inset-block-start: -5px;
    inset-inline-start: calc(100% + 2px);
    display: grid;
    place-items: center;
    inline-size: 14px;
    block-size: 14px;
    padding: 0;
    border: 0;
    border-radius: 50%;
    background: var(--uprim);
    color: var(--uprimfg);
    cursor: pointer;
    pointer-events: auto;
  }

  /* Widen the hit area of the small badge without growing it. */
  .folder-edit::before {
    content: '';
    position: absolute;
    inset: -10px;
  }

  .folder-rename {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto auto;
    align-items: center;
    gap: 4px;
    pointer-events: auto;
  }

  .folder-rename input {
    min-inline-size: 0;
    block-size: 32px;
    padding-inline: 6px;
    border: 1px solid var(--uline);
    border-radius: 6px;
    background: var(--uwell);
    color: var(--ufg);
    font: 600 13px var(--font-ui);
  }

  /* Beats the rename field's input rule so the picker stays a circle. */
  .folder-rename .folder-color-input {
    inline-size: 28px;
    block-size: 28px;
    padding: 0;
    border: 2px solid oklch(100% 0 none / 0.8);
    border-radius: 50%;
    background: none;
    cursor: pointer;
  }

  .folder-color-input::-webkit-color-swatch-wrapper {
    padding: 0;
  }
  .folder-color-input::-webkit-color-swatch {
    border: 0;
    border-radius: 50%;
  }
  .folder-color-input::-moz-color-swatch {
    border: 0;
    border-radius: 50%;
  }

  .folder-rename-error {
    margin: 0;
    font: 500 12px/1.3 var(--font-ui);
  }

  .folder-front span {
    font: 500 12px/1.2 var(--font-ui);
  }

  .folder-delete {
    position: absolute;
    inset-block-start: 8px;
    inset-inline-end: 8px;
    z-index: 3;
    display: grid;
    border-radius: var(--radius-control, 10px);
    color-scheme: light;
    background: color-mix(in oklch, var(--usurf) 60%, transparent);
  }

  .folder-meta {
    overflow-wrap: anywhere;
    display: block;
    text-align: center;
    padding-block-start: 6px;
    color: var(--ufg3);
    font: 500 11px/1.3 var(--font-mono);
  }

  .folder-card:has(.folder-link:active) .folder-panel::before {
    background-color: var(--folder-base);
  }

  /* DESIGN.md touch targets: 44px on coarse pointers. */
  @media (pointer: coarse) {
    .folder-edit::before {
      inset: -15px;
    }
    .folder-rename .folder-color-input {
      inline-size: 44px;
      block-size: 44px;
    }
  }

  @media (hover: hover) and (pointer: fine) {
    .folder-edit {
      opacity: 0;
    }
    .folder-card:hover .folder-edit,
    .folder-edit:focus-visible {
      opacity: 1;
    }
    .folder-panel {
      transform: perspective(720px) rotateX(0deg);
    }
    .folder-card:hover .folder-panel {
      transform: perspective(720px) rotateX(-41deg);
    }
  }

  /* Only the motion waits on the preference; the open flap state does not. */
  @media (hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference) {
    .folder-panel {
      transition: transform var(--duration-menu) var(--ease-out);
    }
  }
</style>
