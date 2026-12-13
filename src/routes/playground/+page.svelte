<script lang="ts">
  import { onDestroy, tick } from 'svelte';
  import { Button } from '$goldfin/lib/index.js';
  import ConnectorDialog from '#lib/connectors/ConnectorDialog.svelte';
  import ConnectorToast from '#lib/connectors/ConnectorToast.svelte';
  import { connectorStore } from '#lib/connectors/store.svelte.js';
  import LlmPlayground from './LlmPlayground.svelte';
  import OcrPlayground from './OcrPlayground.svelte';
  import PlaygroundStart from './PlaygroundStart.svelte';
  import './playground.css';

  type Mode = 'ocr' | 'llm';

  let mode = $state<Mode | null>(null);
  let llmInput = $state('');
  let workspace: HTMLDivElement;

  const modeTitle = $derived(mode === 'ocr' ? 'OCR Playground' : 'LLM Playground');

  onDestroy(() => {
    connectorStore.saveNotice = '';
  });

  async function open(modeToOpen: Mode | null, input = ''): Promise<void> {
    connectorStore.saveNotice = '';
    llmInput = input;
    mode = modeToOpen;
    await tick();
    workspace.focus();
  }
</script>

<svelte:head>
  <title>{mode ? modeTitle : 'Playground'} · Goldfin</title>
</svelte:head>

{#snippet header()}
  <header class="playground-head od-field">
    <div class="playground-heading">
      <h1 class="page-title">{modeTitle}</h1>
      <Button type="button" onclick={() => open(null)}>Back to Playground</Button>
    </div>
    <p class="page-lead">
      {mode === 'ocr'
        ? 'Analyze a Document and inspect the extracted text.'
        : 'Run input text through an LLM Connector with optional system instructions.'}
    </p>
  </header>
{/snippet}

<div
  class="playground-page"
  class:master-detail-page={mode !== null}
  bind:this={workspace}
  tabindex="-1"
>
  {#if mode === 'ocr'}
    <OcrPlayground {header} onUseInLlm={(input: string) => open('llm', input)} />
  {:else if mode === 'llm'}
    <LlmPlayground {header} bind:input={llmInput} />
  {:else}
    <PlaygroundStart onChoose={open} />
  {/if}
</div>

{#if mode}
  <ConnectorDialog />
  <ConnectorToast />
{/if}

<style>
  .playground-heading {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 12px;
  }
</style>
