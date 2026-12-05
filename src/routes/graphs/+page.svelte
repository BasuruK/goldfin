<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import { Button, ConfirmDialog, Dialog, Input, Section } from '$goldfin/lib/index.js';
  import { formatUpdatedAt } from '#lib/graphs/api.ts';
  import {
    createGraph,
    deleteGraph,
    disposeGraphsPage,
    graphStore,
    loadGraphList
  } from '#lib/graphs/store.svelte.js';

  let createOpen = $state(false);

  onMount(() => {
    void loadGraphList();
  });

  onDestroy(() => {
    disposeGraphsPage();
  });

  async function createAndOpen(): Promise<void> {
    const id = await createGraph();
    if (!id) return;
    createOpen = false;
    await goto(`/graphs/editor/?id=${encodeURIComponent(id)}`);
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
        <li class="graph-row">
          <a class="graph-row-name" href={`/graphs/editor/?id=${encodeURIComponent(graph.id)}`}>
            {graph.name}
          </a>
          <span class="graph-row-meta">{graph.nodes.length} nodes</span>
          <span class="graph-row-meta">{formatUpdatedAt(graph.updatedAt)}</span>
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
    gap: 8px;
  }

  .graph-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto auto;
    align-items: center;
    gap: 16px;
    padding: 12px 16px;
    border: 1px solid var(--uline);
    border-radius: 8px;
    background: var(--uhead);
  }

  .graph-row-name {
    font: 600 13px var(--font-ui);
    color: var(--ufg);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .graph-row-meta {
    font: 500 12px var(--font-mono);
    color: var(--ufg3);
    font-variant-numeric: tabular-nums;
  }
</style>
