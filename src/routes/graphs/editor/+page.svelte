<script lang="ts">
  import { onMount } from 'svelte';
  import { page } from '$app/state';
  import { ApiError } from '#lib/request-core.ts';
  import { getWorkflow, type SavedWorkflow } from '#lib/graphs/api.ts';
  import { Section } from '$goldfin/lib/index.js';

  type LoadState = { kind: 'loading' } | { kind: 'failed'; message: string } | { kind: 'loaded'; graph: SavedWorkflow };

  let state = $state<LoadState>({ kind: 'loading' });

  onMount(() => {
    const id = page.url.searchParams.get('id') ?? '';
    if (!id) {
      state = { kind: 'failed', message: 'This link does not name a Node Graph.' };
      return;
    }
    void getWorkflow(id)
      .then(graph => {
        state = { kind: 'loaded', graph };
      })
      .catch((error: unknown) => {
        state = {
          kind: 'failed',
          message: error instanceof ApiError ? error.message : 'Could not load the Node Graph. Try again.'
        };
      });
  });
</script>

<svelte:head>
  <title>Node Graph · Goldfin</title>
</svelte:head>

<div class="graph-editor-page">
  <header class="od-field">
    <h1 class="page-title">{state.kind === 'loaded' ? state.graph.name : 'Node Graph'}</h1>
    <p class="page-lead">The canvas for building this graph lands next.</p>
  </header>

  {#if state.kind === 'loading'}
    <Section title="Node Graph" id="graph-editor-loading">
      <p class="note" role="status">Loading Node Graph…</p>
    </Section>
  {:else if state.kind === 'failed'}
    <Section title="Node Graph unavailable" id="graph-editor-failed">
      <p class="note" role="alert">{state.message}</p>
    </Section>
  {:else}
    <Section title="Nodes" id="graph-editor-nodes">
      <p class="note">{state.graph.nodes.length} nodes saved.</p>
    </Section>
  {/if}

  <a class="graph-editor-back" href="/graphs/">Back to Node Graphs</a>
</div>

<style>
  .graph-editor-page {
    display: grid;
    gap: 24px;
    max-inline-size: 960px;
  }

  .graph-editor-back {
    font: 500 13px var(--font-ui);
    color: var(--ufg2);
  }
</style>
