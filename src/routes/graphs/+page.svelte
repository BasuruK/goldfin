<script lang="ts">
  import { onDestroy, onMount, tick } from 'svelte';
  import { goto } from '$app/navigation';
  import { Button, ConfirmDialog, Dialog, Icon, Input, Section } from '$goldfin/lib/index.js';
  import { formatUpdatedAt, graphNameError } from '#lib/graphs/api.ts';
  import { messageFor } from '#lib/request-core.ts';
  import {
    createGraph,
    deleteGraph,
    disposeGraphsPage,
    graphStore,
    loadGraphList,
    renameGraph
  } from '#lib/graphs/store.svelte.js';

  let createOpen = $state(false);
  let renameDraft = $state<{ id: string; name: string; saving: boolean; error: string } | null>(null);
  let renameInput = $state<HTMLInputElement>();

  onMount(() => {
    void loadGraphList();
  });

  onDestroy(() => {
    renameDraft = null;
    disposeGraphsPage();
  });

  async function createAndOpen(): Promise<void> {
    const id = await createGraph();
    if (!id) return;
    createOpen = false;
    await goto(`/graphs/editor/?id=${encodeURIComponent(id)}`);
  }

  async function startRename(id: string, name: string): Promise<void> {
    if (renameDraft?.saving) return;
    renameDraft = { id, name, saving: false, error: '' };
    await tick();
    renameInput?.focus();
    renameInput?.select();
  }

  async function closeRename(id: string): Promise<void> {
    renameDraft = null;
    await tick();
    document.getElementById(`rename-graph-${id}`)?.focus();
  }

  async function saveRename(previousName: string): Promise<void> {
    const draft = renameDraft;
    if (!draft || draft.saving) return;
    const name = draft.name.trim();
    draft.error = graphNameError(name) ?? '';
    if (draft.error) return;
    if (name === previousName) {
      await closeRename(draft.id);
      return;
    }
    draft.saving = true;
    try {
      await renameGraph(draft.id, name);
      if (renameDraft === draft) await closeRename(draft.id);
    } catch (error) {
      if (renameDraft !== draft) return;
      draft.saving = false;
      draft.error = messageFor(error, 'Could not rename the Node Graph. Try again.');
    }
  }
</script>

<svelte:head>
  <title>Node Graphs · Goldfin</title>
</svelte:head>

<div class="graphs-page">
  <header class="od-field">
    <h1 class="page-title">Node Graphs</h1>
    <p class="page-lead">Build the OCR and LLM connections a Workflow runs.</p>
  </header>

  <div class="graphs-actions">
    <Dialog
      bind:open={createOpen}
      trigger="New node graph"
      title="New Node Graph"
      description="Name the graph. You can add nodes to it next."
    >
      <Input
        label="Node Graph name"
        maxlength={80}
        required
        bind:value={graphStore.nameDraft}
        disabled={graphStore.creating}
      />
      {#if graphStore.createError}
        <p class="note error" role="alert">{graphStore.createError}</p>
      {/if}
      {#snippet actions()}
        <Button type="button" class="primary" disabled={graphStore.creating} onclick={() => void createAndOpen()}>
          {graphStore.creating ? 'Creating…' : 'Create'}
        </Button>
      {/snippet}
    </Dialog>
  </div>

  {#if graphStore.deleteError}
    <p class="note error" role="alert">{graphStore.deleteError}</p>
  {/if}

  {#if graphStore.listState === 'loading' || graphStore.listState === 'idle'}
    <Section title="Node Graphs" id="graphs-loading">
      <p class="note" role="status">Loading Node Graphs…</p>
    </Section>
  {:else if graphStore.listState === 'failed'}
    <Section title="Node Graphs unavailable" id="graphs-failed">
      <p class="note" role="alert">{graphStore.listError}</p>
      <Button type="button" onclick={() => void loadGraphList()}>Retry</Button>
    </Section>
  {:else if graphStore.graphs.length === 0}
    <Section title="No node graphs yet" id="graphs-empty">
      <p class="note">Create a Node Graph to start wiring nodes together.</p>
    </Section>
  {:else}
    <ul class="graph-list">
      {#each graphStore.graphs as graph (graph.id)}
        <li class="graph-folder">
          <div class="folder-card">
            <a class="folder-link" href={`/graphs/editor/?id=${encodeURIComponent(graph.id)}`} aria-label={graph.name}></a>
            <ul class="folder-nodes" aria-label="Node preview">
              {#each graph.nodes.slice(0, 3) as node (node.id)}
                <li class="folder-node">
                  <span class="folder-node-icon" aria-hidden="true"><Icon name="panel" size={16} /></span>
                  <span class="folder-node-name" title={node.name}>{node.name}</span>
                </li>
              {/each}
            </ul>
            <div class="folder-front">
              <span class="folder-rim" aria-hidden="true"></span>
              {#if renameDraft?.id === graph.id}
                <form class="folder-rename" onsubmit={(event) => {
                  event.preventDefault();
                  void saveRename(graph.name);
                }}>
                  <input
                    bind:this={renameInput}
                    bind:value={renameDraft.name}
                    aria-label="Node Graph name"
                    aria-invalid={Boolean(renameDraft.error)}
                    aria-describedby={renameDraft.error ? `rename-error-${graph.id}` : undefined}
                    readonly={renameDraft.saving}
                    onkeydown={(event) => {
                      if (event.key !== 'Escape' || renameDraft?.saving) return;
                      event.stopPropagation();
                      void closeRename(graph.id);
                    }}
                  />
                  <Button type="submit" class="icon" aria-label="Save name" disabled={renameDraft.saving}>
                    <Icon name="check" size={14} />
                  </Button>
                  <Button type="button" class="icon" aria-label="Cancel rename" disabled={renameDraft.saving}
                          onclick={() => void closeRename(graph.id)}>
                    <Icon name="close" size={14} />
                  </Button>
                </form>
                {#if renameDraft.error}
                  <p id={`rename-error-${graph.id}`} class="folder-rename-error" role="alert">{renameDraft.error}</p>
                {/if}
              {:else}
                <button
                  id={`rename-graph-${graph.id}`}
                  class="folder-name"
                  type="button"
                  aria-label={`Rename ${graph.name}`}
                  title="Double-click to rename"
                  ondblclick={() => void startRename(graph.id, graph.name)}
                  onclick={(event) => {
                    if (event.detail === 0 || (event instanceof PointerEvent && event.pointerType === 'touch')) {
                      void startRename(graph.id, graph.name);
                    }
                  }}
                >{graph.name}</button>
              {/if}
              <span>{graph.nodes.length} {graph.nodes.length === 1 ? 'node' : 'nodes'}</span>
            </div>
          </div>
          <div class="folder-meta">
            <time datetime={graph.updatedAt}>{formatUpdatedAt(graph.updatedAt)}</time>
            <ConfirmDialog
              iconTrigger
              tone="bad"
              icon="trash"
              trigger={`Delete ${graph.name}`}
              title="Delete this Node Graph?"
              description="This removes the saved Node Graph. Connectors and Prompts stay."
              action="Delete"
              onConfirm={() => deleteGraph(graph.id)}
            />
          </div>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .graphs-page {
    display: grid;
    gap: 24px;
    max-inline-size: 960px;
  }

  .graphs-actions {
    display: flex;
  }

  .graph-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 210px), 1fr));
    gap: 24px 18px;
  }

  .graph-folder {
    --folder-top: oklch(78% 0.10 236);
    --folder-base: oklch(47% 0.17 259);
    --folder-front: oklch(66% 0.14 250 / 0.38);
    --folder-foot: oklch(38% 0.14 259 / 0.76);
    min-inline-size: 0;
    max-inline-size: 250px;
  }

  .graph-folder:nth-child(3n + 2) {
    --folder-top: oklch(79% 0.13 309);
    --folder-base: oklch(49% 0.19 301);
    --folder-front: oklch(66% 0.18 308 / 0.38);
    --folder-foot: oklch(38% 0.17 300 / 0.76);
  }

  .graph-folder:nth-child(3n) {
    --folder-top: oklch(82% 0.12 70);
    --folder-base: oklch(51% 0.15 41);
    --folder-front: oklch(70% 0.17 52 / 0.38);
    --folder-foot: oklch(40% 0.15 40 / 0.76);
  }

  .folder-card {
    position: relative;
    isolation: isolate;
    display: grid;
    grid-template-rows: 1fr auto;
    align-items: end;
    min-block-size: 206px;
    overflow: clip;
    border-radius: 20px;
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

  .folder-nodes {
    display: flex;
    justify-content: center;
    align-items: end;
    list-style: none;
    margin: 0;
    padding: 24px 24px 22px;
  }

  .folder-node {
    position: relative;
    display: grid;
    align-content: start;
    justify-items: center;
    gap: 7px;
    flex: 0 1 104px;
    min-inline-size: 0;
    block-size: 112px;
    padding: 11px 8px;
    border: 1px solid color-mix(in oklch, var(--folder-top) 40%, var(--uline));
    border-radius: 12px;
    background: var(--usurf);
    color: var(--ufg);
    box-shadow: 0 3px 10px oklch(0% 0 none / 0.20);
    text-align: center;
    rotate: -9deg;
  }

  .folder-node + .folder-node { margin-inline-start: -8px; }
  .folder-node:nth-child(2) { rotate: 8deg; z-index: 1; }
  .folder-node:nth-child(3) { rotate: 15deg; }
  .folder-node:only-child { rotate: -5deg; }

  .folder-node-icon {
    display: grid;
    place-items: center;
    inline-size: 27px;
    block-size: 27px;
    border-radius: 7px;
    background: var(--uwell);
    color: var(--key);
  }

  .folder-node-name {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow: clip;
    overflow-wrap: anywhere;
    font: 600 12px/1.2 var(--font-ui);
  }

  .folder-front,
  .folder-rim::before {
    --edge-offset: 0px;
    --folder-edge:
      0 calc(8px + var(--edge-offset)),
      3px calc(3px + var(--edge-offset)),
      8px var(--edge-offset),
      calc(42% - 4px) var(--edge-offset),
      42% calc(3px + var(--edge-offset)),
      calc(42% + 14px) calc(17px + var(--edge-offset)),
      calc(42% + 20px) calc(20px + var(--edge-offset)),
      calc(100% - 8px) calc(20px + var(--edge-offset)),
      calc(100% - 3px) calc(23px + var(--edge-offset)),
      100% calc(28px + var(--edge-offset));
  }

  .folder-front {
    --folder-shape: polygon(var(--folder-edge), 100% 100%, 0 100%);
    position: relative;
    z-index: 2;
    display: grid;
    align-content: end;
    min-block-size: 106px;
    gap: 4px;
    margin-block-start: -66px;
    padding: 30px 16px 15px;
    text-align: center;
    color: oklch(100% 0 none);
    pointer-events: none;
  }

  .folder-front::before,
  .folder-front::after,
  .folder-rim {
    position: absolute;
    inset: 0;
    clip-path: var(--folder-shape);
    pointer-events: none;
  }

  .folder-front::before {
    content: '';
    z-index: -2;
    background: linear-gradient(155deg, var(--folder-front), var(--folder-foot) 82%);
  }

  .folder-front::after {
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
    background: linear-gradient(105deg, oklch(100% 0 none / 0.70), oklch(100% 0 none / 0.23));
  }

  .folder-name {
    justify-self: center;
    max-inline-size: 100%;
    padding: 0;
    border: 0;
    border-radius: 3px;
    background: transparent;
    color: inherit;
    text-align: center;
    overflow-wrap: anywhere;
    cursor: text;
    pointer-events: auto;
    font: 700 16px/1.2 var(--font-ui);
  }

  .folder-rename {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto;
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

  .folder-rename-error {
    margin: 0;
    font: 500 12px/1.3 var(--font-ui);
  }

  .folder-front span { font: 500 12px/1.2 var(--font-ui); }

  .folder-meta {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding-block-start: 6px;
    color: var(--ufg3);
    font: 500 11px/1.3 var(--font-mono);
  }

  .folder-card:has(.folder-link:active) .folder-front::before { background-color: var(--folder-base); }

  @media (hover: hover) and (pointer: fine) {
    .folder-card:hover .folder-name { text-decoration: underline; }
  }

  @media (hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference) {
    .folder-node { transition: translate var(--duration-menu) var(--ease-out); }
    .folder-card:hover .folder-node { translate: 0 -12px; }
    .folder-card:hover .folder-node:nth-child(2) { translate: 0 -17px; }
  }
</style>
