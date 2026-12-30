<script lang="ts">
  import { Button, Icon, Input, Pill, Select, Switch, Tabs } from '$goldfin/lib/index.js';
  import { enabledModelIds } from '../llm/api.ts';
  import { graphEdges, isSide, operationLabel, type Ports } from '../graph-model.ts';
  import {
    badgeForConnector,
    connectorShowsModels,
    nodeKindForConnector,
    type WorkflowNodeDraft
  } from '../workflows/api.ts';
  import {
    connectorSelectItems,
    disconnectGraphEdge,
    graphEditorStore as store,
    patchGraphNode,
    promptSelectItems,
    removeGraphNode,
    sampleFor,
    setSample
  } from './editor-store.svelte.js';
  import DatasetNodeSettings from './DatasetNodeSettings.svelte';

  let { node }: { node: WorkflowNodeDraft } = $props();
  const connector = $derived(store.connectors.find((entry) => entry.id === node.connectorId));
  const kind = $derived(nodeKindForConnector(connector));
  const nodes = $derived(store.draft?.nodes ?? []);
  const edges = $derived(
    graphEdges(nodes).filter((edge) => edge.source === node.id || edge.target === node.id)
  );
  const formats = ['text', 'toon', 'json'].map((value) => ({
    value,
    label: value === 'text' ? 'Text' : value.toUpperCase()
  }));
  const sides = ['top', 'right', 'bottom', 'left'].map((value) => ({ value, label: value }));
  const badge = $derived(operationLabel(node) ?? badgeForConnector(connector));

  function setFormat(format: string) {
    if (format === 'text' || format === 'json' || format === 'toon')
      patchGraphNode(node.id, { format });
  }

  function changePort(target: WorkflowNodeDraft, source: string, key: keyof Ports, value: string) {
    if (!isSide(value)) return;
    const pair = target.ports?.[source] ?? { source: 'bottom', target: 'top' };
    patchGraphNode(target.id, { ports: { ...target.ports, [source]: { ...pair, [key]: value } } });
  }
</script>

<header>
  <Pill>{badge}</Pill>
  <Button
    type="button"
    class="icon"
    aria-label="Remove node"
    title="Delete node"
    onclick={() => removeGraphNode(node.id)}
  >
    <Icon name="trash" size={16} />
  </Button>
</header>
<Tabs
  label="Node inspector"
  items={[
    { value: 'setup', label: 'Setup', children: setup },
    { value: 'wiring', label: 'Wiring', children: wiring },
    { value: 'sample', label: 'Sample', children: sample }
  ]}
/>

{#snippet setup()}
  <div class="fields">
    <Input
      label="Node name"
      maxlength={80}
      bind:value={() => node.name, (name: string) => patchGraphNode(node.id, { name })}
    />
    {#if node.operation === 'file'}
      <p>Choose the Document in Workflows. Connect this File to one or more OCR or LLM nodes.</p>
      <p>
        OCR accepts PDF, JPEG, PNG and DOCX. LLMs accept UTF-8 text. PDF and image support varies by
        model.
      </p>
    {:else if node.operation === 'dataset'}
      <DatasetNodeSettings {node} />
    {:else if node.operation === 'display'}
      <Switch
        label="Active"
        bind:checked={
          () => !node.inactive, (active: boolean) => patchGraphNode(node.id, { inactive: !active })
        }
      />
      <p>Workflows shows active Displays in numeric order.</p>
    {:else if node.operation === 'toon-json'}
      <p>
        Converts a TOON object or array to JSON. Use two spaces per level. Connect a Display to show
        the result in Workflows.
      </p>
    {:else}
      <Select
        label="Connector"
        items={connectorSelectItems()}
        bind:value={
          () => node.connectorId, (connectorId: string) => patchGraphNode(node.id, { connectorId })
        }
      />
      {#if connector && connectorShowsModels(connector.providerType)}
        <Select
          label="Model"
          items={enabledModelIds(connector).map((id) => ({ value: id, label: id }))}
          bind:value={() => node.modelId, (modelId: string) => patchGraphNode(node.id, { modelId })}
        />
      {/if}
      {#if kind === 'llm'}
        <Select
          label="Prompt"
          items={promptSelectItems()}
          bind:value={
            () => node.promptId, (promptId: string) => patchGraphNode(node.id, { promptId })
          }
        />
        <Select
          label="Expected output"
          items={formats}
          bind:value={() => node.format ?? 'text', setFormat}
        />
        <p>Match the format requested by your Prompt. This leaves the Prompt unchanged.</p>
      {:else}
        <p>This node reads the Document.</p>
      {/if}
    {/if}
  </div>
{/snippet}

{#snippet wiring()}
  <div class="fields">
    {#each edges as edge (edge.id)}
      {@const target = nodes.find((item) => item.id === edge.target)}
      {@const source = nodes.find((item) => item.id === edge.source)}
      {#if target && source}
        <header>
          <strong>{source.name} → {target.name}</strong>
          <Button
            class="icon"
            aria-label="Remove connection"
            onclick={() => disconnectGraphEdge(source.id, target.id)}
          >
            <Icon name="close" />
          </Button>
        </header>
        <div class="pair">
          <Select
            label="From"
            items={sides}
            bind:value={
              () => target.ports?.[source.id]?.source ?? 'bottom',
              (side: string) => changePort(target, source.id, 'source', side)
            }
          />
          <Select
            label="To"
            items={sides}
            bind:value={
              () => target.ports?.[source.id]?.target ?? 'top',
              (side: string) => changePort(target, source.id, 'target', side)
            }
          />
        </div>
      {/if}
    {:else}
      <p>No connections yet.</p>
    {/each}
    <p>Drag between any two ports. Select × on the line to disconnect.</p>
  </div>
{/snippet}

{#snippet sample()}
  <div class="fields">
    <strong>{store.checks[node.id]?.text ?? 'Unchecked'}</strong>
    {#if !node.operation}
      <label>
        Sample response · {(node.format ?? 'text').toUpperCase()}
        <textarea
          rows="6"
          value={sampleFor(node)}
          oninput={(event) => setSample(node.id, event.currentTarget.value)}></textarea>
      </label>
    {:else if node.operation === 'file' || node.operation === 'dataset'}
      <p>Check paths checks wiring without a Document.</p>
    {:else}
      <p>Uses the upstream sample.</p>
    {/if}
    <p>
      Check paths uses sample responses without contacting providers. Goldfin checks TOON on the
      API. Samples are never saved.
    </p>
  </div>
{/snippet}

<style>
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    overflow-wrap: anywhere;
  }
  .fields {
    display: grid;
    gap: 14px;
    padding-block-start: 12px;
  }
  .pair {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 10px;
  }
  p {
    font: 400 12px/1.5 var(--font-ui);
    color: var(--ufg3);
    margin: 0;
  }
  textarea {
    display: block;
    width: 100%;
    margin-block-start: 8px;
    resize: vertical;
    background: var(--ubg);
    color: var(--ufg);
    border: 1px solid var(--uline);
    border-radius: 8px;
    padding: 10px;
    font: 12px/1.5 var(--font-mono);
  }
</style>
