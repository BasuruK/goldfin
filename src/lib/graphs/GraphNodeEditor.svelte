<script lang="ts">
  import { Button, Icon, Input, Pill, Select } from '$goldfin/lib/index.js';
  import { enabledModelIds } from '../llm/api.ts';
  import { badgeForProvider, connectorShowsModels, nodeKindForProvider, type WorkflowNodeDraft } from '../workflows/api.ts';
  import {
    connectorSelectItems,
    graphEditorStore,
    patchGraphNode,
    promptSelectItems,
    removeGraphNode
  } from './editor-store.svelte.js';

  let { node }: { node: WorkflowNodeDraft } = $props();

  const connector = $derived(graphEditorStore.connectors.find(entry => entry.id === node.connectorId));
  const kind = $derived(connector ? nodeKindForProvider(connector.providerType) : null);
  const badge = $derived(badgeForProvider(connector?.providerType));
  const showModels = $derived(connector ? connectorShowsModels(connector.providerType) : false);
  const showPrompt = $derived(kind === 'llm');

  const connectorItems = $derived(connectorSelectItems());
  const modelItems = $derived(enabledModelIds(connector).map(id => ({ value: id, label: id })));
  const promptItems = $derived(promptSelectItems());

  const panelBusy = $derived(graphEditorStore.saving);
</script>

<div class="wf-editor wf-node">
  <header class="wf-editor-head">
    <Pill>{badge}</Pill>
    <Input
      label="Node name"
      maxlength={80}
      bind:value={() => node.name, (value: string) => patchGraphNode(node.id, { name: value })}
      disabled={panelBusy}
    />
    <Button
      type="button"
      class="icon"
      aria-label="Remove node"
      disabled={panelBusy}
      onclick={() => removeGraphNode(node.id)}
    >
      <Icon name="trash" size={16} />
    </Button>
  </header>

  {#if kind === 'document'}
    <p class="note">This node reads the Document.</p>
  {/if}

  <div class="wf-connection-body">
    <Select
      label="Connector"
      items={connectorItems}
      bind:value={() => node.connectorId, (value: string) => patchGraphNode(node.id, { connectorId: value })}
      disabled={panelBusy || connectorItems.length === 0}
    />
    {#if showModels}
      <Select
        label="Model"
        items={modelItems}
        bind:value={() => node.modelId, (value: string) => patchGraphNode(node.id, { modelId: value })}
        disabled={panelBusy || modelItems.length === 0}
      />
    {/if}
    {#if showPrompt}
      <Select
        label="Prompt"
        items={promptItems}
        bind:value={() => node.promptId, (value: string) => patchGraphNode(node.id, { promptId: value })}
        disabled={panelBusy || promptItems.length === 0}
      />
    {/if}
  </div>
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
  .wf-connection-body {
    display: grid;
    gap: 12px;
  }
</style>