<script lang="ts">
  import { Button, CopyButton, Icon, Input, Pill, Select } from '$goldfin/lib/index.js';
  import { enabledModelIds } from '../llm/api.ts';
  import { badgeForProvider, connectorShowsModels, nodeKindForProvider, type WorkflowNodeDraft } from './api.ts';
  import { promptMeta } from './probe-view.ts';
  import {
    connectorSelectItems,
    isPromptDirty,
    moveNodeInput,
    nodeLabel,
    patchWorkflowNode,
    promptDraftText,
    promptSelectItems,
    removeWorkflowNode,
    resetPromptDraft,
    setPromptDraft,
    toggleNodeInput,
    workflowStore
  } from './store.svelte.js';

  let { node }: { node: WorkflowNodeDraft } = $props();

  const connector = $derived(workflowStore.connectors.find(entry => entry.id === node.connectorId));
  const kind = $derived(connector ? nodeKindForProvider(connector.providerType) : null);
  const badge = $derived(badgeForProvider(connector?.providerType));
  const showModels = $derived(connector ? connectorShowsModels(connector.providerType) : false);
  const showPrompt = $derived(kind === 'llm');
  const showInputs = $derived(kind === 'llm');

  const connectorItems = $derived(connectorSelectItems());
  const modelItems = $derived(enabledModelIds(connector).map(id => ({ value: id, label: id })));
  const promptItems = $derived(promptSelectItems());
  const upstreamItems = $derived(
    workflowStore.draft
      ? workflowStore.draft.nodes
          .filter(entry => entry.id !== node.id)
          .map(entry => ({ value: entry.id, label: entry.name.trim() || entry.id }))
      : []
  );
  const inputOrder = $derived(node.inputNodeIds);
  const reorderVisible = $derived(inputOrder.length >= 2);
  const uncheckedUpstream = $derived(upstreamItems.filter(item => !inputOrder.includes(item.value)));

  const prompt = $derived(workflowStore.prompts.find(p => p.id === node.promptId));
  const draft = $derived(promptDraftText(node.promptId));
  const dirty = $derived(isPromptDirty(node.promptId));
  const version = $derived(prompt?.latestVersion?.version);
</script>

<div class="wf-editor wf-node">
  <header class="wf-editor-head">
    <Pill>{badge}</Pill>
    <Input
      label="Node name"
      maxlength={80}
      bind:value={() => node.name, (value: string) => patchWorkflowNode(node.id, { name: value })}
      disabled={workflowStore.saving || workflowStore.probeBusy}
    />
    <Button
      type="button"
      class="icon"
      aria-label="Remove node"
      disabled={workflowStore.saving || workflowStore.probeBusy}
      onclick={() => removeWorkflowNode(node.id)}
    >
      <Icon name="trash" size={16} />
    </Button>
  </header>

  {#if showPrompt}
    <div class="wf-prompt-block">
      <div class="wf-prompt-meta-row">
        <Select
          label="Prompt"
          items={promptItems}
          bind:value={() => node.promptId, (value: string) => patchWorkflowNode(node.id, { promptId: value })}
          disabled={workflowStore.saving || workflowStore.probeBusy || promptItems.length === 0}
        />
        <span class="wf-prompt-meta" class:dirty title="Estimated as characters ÷ 4. The Probe reports actual usage.">
          {promptMeta(draft, version, dirty)}
        </span>
        <Button
          type="button"
          variant="text"
          size="small"
          disabled={!dirty}
          onclick={() => resetPromptDraft(node.promptId)}
        >Reset</Button>
        <CopyButton label="Copy" text={draft} />
      </div>
      {#if node.promptId && prompt}
        <textarea
          class="wf-prompt"
          aria-label="Prompt content"
          spellcheck={false}
          value={draft}
          disabled={workflowStore.saving || workflowStore.probeBusy}
          oninput={(e) => setPromptDraft(node.promptId, e.currentTarget.value)}
        ></textarea>
      {:else}
        <div class="wf-prompt-placeholder">
          <p class="note">
            Choose a Prompt for this node, or create one in <a href="/prompts/">Prompts</a>.
          </p>
        </div>
      {/if}
    </div>
  {:else if kind === 'document'}
    <p class="note">This node reads the Document.</p>
  {/if}

  <details class="wf-connection" open={kind === 'document' || showInputs}>
    <summary>Connection</summary>
    <div class="wf-connection-body">
      <Select
        label="Connector"
        items={connectorItems}
        bind:value={() => node.connectorId, (value: string) => patchWorkflowNode(node.id, { connectorId: value })}
        disabled={workflowStore.saving || workflowStore.probeBusy || connectorItems.length === 0}
      />
      {#if showModels}
        <Select
          label="Model"
          items={modelItems}
          bind:value={() => node.modelId, (value: string) => patchWorkflowNode(node.id, { modelId: value })}
          disabled={workflowStore.saving || workflowStore.probeBusy || modelItems.length === 0}
        />
      {/if}
      {#if showInputs && (inputOrder.length > 0 || uncheckedUpstream.length > 0)}
        <fieldset class="wf-inputs">
          <legend class="label">Upstream inputs</legend>
          <p class="field-desc">Fan-in order sets the heading sequence for LLM input.</p>
          {#if inputOrder.length > 0}
            <ul class="wf-input-list">
              {#each inputOrder as fromId, index (fromId)}
                <li class="wf-input-row">
                  <span class="wf-input-order">#{index + 1}</span>
                  <span class="wf-input-name">{nodeLabel(fromId)}</span>
                  <Button
                    type="button"
                    class="icon"
                    aria-label={`Remove ${nodeLabel(fromId)} from inputs`}
                    disabled={workflowStore.saving || workflowStore.probeBusy}
                    onclick={() => toggleNodeInput(node.id, fromId, false)}
                  >
                    <Icon name="trash" size={14} />
                  </Button>
                  {#if reorderVisible}
                    <span class="wf-input-actions">
                      <Button
                        type="button"
                        class="icon wf-chevron-up"
                        aria-label={`Move ${nodeLabel(fromId)} up in input order`}
                        disabled={workflowStore.saving || workflowStore.probeBusy || index === 0}
                        onclick={() => moveNodeInput(node.id, fromId, 'up')}
                      >
                        <Icon name="chevron" size={14} />
                      </Button>
                      <Button
                        type="button"
                        class="icon"
                        aria-label={`Move ${nodeLabel(fromId)} down in input order`}
                        disabled={workflowStore.saving || workflowStore.probeBusy || index === inputOrder.length - 1}
                        onclick={() => moveNodeInput(node.id, fromId, 'down')}
                      >
                        <Icon name="chevron" size={14} />
                      </Button>
                    </span>
                  {/if}
                </li>
              {/each}
            </ul>
          {/if}
          {#if uncheckedUpstream.length > 0}
            <ul class="wf-input-list wf-input-pool">
              {#each uncheckedUpstream as item (item.value)}
                <li class="wf-input-row">
                  <label class="wf-input-check">
                    <input
                      type="checkbox"
                      checked={false}
                      disabled={workflowStore.saving || workflowStore.probeBusy}
                      onchange={(event) => toggleNodeInput(node.id, item.value, event.currentTarget.checked)}
                    />
                    <span>{item.label}</span>
                  </label>
                </li>
              {/each}
            </ul>
          {/if}
        </fieldset>
      {:else if showInputs}
        <p class="note">Add another node to wire upstream inputs.</p>
      {/if}
    </div>
  </details>
</div>

<style>
  .wf-editor {
    display: flex;
    flex-direction: column;
    gap: 16px;
    flex: 1 1 auto;
    min-block-size: 0;
  }
  .wf-editor-head {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: end;
    gap: 10px;
  }
  .wf-editor-head > :global(.pill) {
    margin-block-end: 6px;
  }
  .wf-editor-head :global(.field) {
    min-inline-size: 0;
  }
  .wf-prompt-block {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .wf-prompt-meta-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 10px;
  }
  .wf-prompt-meta-row :global(.field) {
    flex: 1 1 160px;
    min-inline-size: 120px;
  }
  .wf-prompt-meta-row :global(.copy-btn) {
    justify-self: end;
  }
  .wf-prompt-meta {
    font: 400 11.5px var(--font-mono);
    color: var(--ufg3);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .wf-prompt-meta.dirty :global(.warn-bit) {
    color: var(--ufg2);
  }
  .wf-connection {
    flex: none;
  }
  .wf-prompt {
    display: block;
    block-size: min(60dvh, 480px);
    min-block-size: min(240px, 32dvh);
    overflow-y: auto;
    resize: none;
    inline-size: 100%;
    padding: 14px 16px;
    border: 0;
    border-radius: 8px;
    background: var(--upwell);
    box-shadow: var(--upwellshadow);
    font: 400 12.5px/1.7 var(--font-mono);
    color: var(--ufg2);
    tab-size: 2;
  }
  .wf-prompt:focus-visible {
    outline: 2px solid var(--ufg);
    outline-offset: 3px;
  }
  .wf-prompt-placeholder {
    min-block-size: min(240px, 32dvh);
    block-size: min(60dvh, 480px);
    display: grid;
    place-items: center;
    border: 1px dashed var(--uline);
    border-radius: 8px;
    padding: 16px;
  }
  .wf-connection summary {
    font: 600 13px var(--font-ui);
    color: var(--ufg2);
    cursor: pointer;
  }
  .wf-connection-body {
    display: grid;
    gap: 12px;
    margin-block-start: 12px;
  }
  .wf-inputs {
    margin: 0;
    padding: 0;
    border: 0;
    display: grid;
    gap: 8px;
  }
  .wf-input-list {
    margin: 0;
    padding: 0;
    list-style: none;
    display: grid;
    gap: 6px;
  }
  .wf-input-row {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
  .wf-input-order {
    font: 600 11px var(--font-mono);
    color: var(--ufg2);
  }
  .wf-input-actions :global(.wf-chevron-up .lni) {
    transform: rotate(180deg);
  }
</style>