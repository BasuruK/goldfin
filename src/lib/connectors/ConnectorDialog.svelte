<script lang="ts">
  import { Dialog as Primitive } from 'bits-ui';
  import {
    DialogBody,
    Button,
    ConfirmDialog,
    LoadingButton,
    DialogHeader,
    Input,
    Select
  } from '$goldfin/lib/index.js';
  import type { FoundryConnectorKind } from '../connector-kind.ts';
  import ModelPanel from './ModelPanel.svelte';
  import {
    closeDialog,
    confirmPendingBaseUrl,
    connectorStore,
    dismissPendingBaseUrl,
    patchDraft,
    saveDraft,
    setDraftProviderType
  } from './store.svelte.js';
  import {
    AZURE_FOUNDRY_PROVIDER_TYPE,
    AZURE_OCR_PROVIDER_TYPE,
    DEFAULT_AZURE_OCR_API_VERSION,
    DEFAULT_PROVIDER_TYPE,
    PROVIDER_SELECT_ITEMS,
    defaultLlmApiMode,
    hasSelectableLlmApiMode,
    isModelOwningProvider,
    isSavableProvider,
    providerByType,
    type LlmApiMode,
    type ProviderType
  } from './providers.js';
  import type { SaveErrorField } from './api.js';

  const record = $derived(connectorStore.draft);
  const provider = $derived(record ? providerByType(record.providerType) : null);

  let providerType = $state<ProviderType>(DEFAULT_PROVIDER_TYPE);
  let llmApiMode = $state<LlmApiMode>(defaultLlmApiMode(DEFAULT_PROVIDER_TYPE));

  $effect(() => {
    if (record) {
      providerType = record.providerType;
      llmApiMode = record.llmApiMode;
    }
  });

  $effect(() => {
    if (!record || providerType === record.providerType) return;
    setDraftProviderType(providerType);
  });

  $effect(() => {
    if (!record || llmApiMode === record.llmApiMode) return;
    patchDraft({ llmApiMode });
  });

  function onOpenChange(next: boolean): void {
    if (!next) closeDialog();
  }

  type DraftField = 'name' | 'baseUrl' | 'apiVersion' | 'apiKey' | 'credentialLabel' | 'llmApiMode';

  function fieldInput(field: DraftField, event: Event): void {
    if (!record) return;
    const target = event.currentTarget;
    if (!(target instanceof HTMLInputElement)) return;
    patchDraft({ [field]: target.value });
  }

  const editing = $derived(connectorStore.dialogMode === 'edit');
  const saving = $derived(connectorStore.saving);
  const fieldsDisabled = $derived(saving);
  const savableProvider = $derived(record ? isSavableProvider(record.providerType) : false);
  const saveUnavailable = $derived(record !== null && !savableProvider);
  const isAzureOcr = $derived(record?.providerType === AZURE_OCR_PROVIDER_TYPE);
  const isFoundry = $derived(record?.providerType === AZURE_FOUNDRY_PROVIDER_TYPE);
  const foundryKinds: { value: FoundryConnectorKind; label: string }[] = [
    { value: 'ocr', label: 'OCR' },
    { value: 'llm', label: 'LLM' }
  ];
  const showModels = $derived(record ? isModelOwningProvider(record.providerType) : false);
  const showLlmApiMode = $derived(record ? hasSelectableLlmApiMode(record.providerType) : false);
  const llmApiModeItems = [
    { value: 'responses' as LlmApiMode, label: 'Responses API' },
    { value: 'chat_completions' as LlmApiMode, label: 'Chat completions' }
  ];

  function fieldError(field: SaveErrorField): string {
    return connectorStore.saveErrorField === field ? connectorStore.saveError : '';
  }

  const generalSaveError = $derived(
    connectorStore.saveError && !connectorStore.saveErrorField ? connectorStore.saveError : ''
  );
</script>

<Primitive.Root open={connectorStore.dialogOpen} {onOpenChange}>
  <Primitive.Portal>
    <Primitive.Overlay class="gf-overlay" />
    {#if record && provider}
      <Primitive.Content
        class={showModels ? 'gf-modal connector-dialog with-models' : 'gf-modal connector-dialog'}
        aria-describedby="connector-dialog-desc"
      >
        <div class="modal connector-form-panel">
          <DialogHeader
            parts={Primitive}
            title={record.name.trim()
              ? record.name
              : editing
                ? `Edit ${provider.label}`
                : `Connect to ${provider.label}`}
            description={editing
              ? 'Leave API Key blank to keep the current Credential.'
              : 'Nothing is stored until you Save.'}
            icon={provider.icon}
            close
          />
          <DialogBody>
            <p id="connector-dialog-desc" class="sr-only">
              {#if editing}
                Edit a saved Connector. Save changes keeps your updates; Cancel closes without
                saving.
              {:else}
                Configure a Connector. Choose Save to store the Connector; Cancel discards the
                draft.
              {/if}
            </p>
            <div class="connector-form">
              <Select
                label="Provider"
                items={PROVIDER_SELECT_ITEMS}
                bind:value={providerType}
                disabled={fieldsDisabled || editing}
              />
              {#if isFoundry}
                <Select
                  label="Connector kind"
                  items={foundryKinds}
                  bind:value={
                    () => record.kind, (kind: FoundryConnectorKind) => patchDraft({ kind })
                  }
                  disabled={fieldsDisabled}
                />
              {/if}
              <Input
                label="Name"
                value={record.name}
                oninput={(e: Event) => fieldInput('name', e)}
                placeholder={provider.label}
                disabled={fieldsDisabled}
                error={fieldError('name')}
              />
              <Input
                label="Base URL"
                inlineMessage
                value={record.baseUrl}
                oninput={(e: Event) => fieldInput('baseUrl', e)}
                type="url"
                autocomplete="off"
                spellcheck="false"
                disabled={fieldsDisabled}
                error={fieldError('baseUrl')}
                description={isFoundry && record.kind === 'llm'
                  ? 'Use the Foundry base URL ending in /openai/v1.'
                  : undefined}
              />
              {#if isAzureOcr}
                <Input
                  label="API version"
                  inlineMessage
                  value={record.apiVersion || DEFAULT_AZURE_OCR_API_VERSION}
                  oninput={(e: Event) => fieldInput('apiVersion', e)}
                  autocomplete="off"
                  spellcheck="false"
                  disabled={fieldsDisabled}
                  description="Azure Document Intelligence REST API version."
                />
              {:else if showLlmApiMode}
                <Select
                  label="LLM API mode"
                  items={llmApiModeItems}
                  bind:value={llmApiMode}
                  disabled={fieldsDisabled}
                />
              {/if}
              <Input
                label="API Key"
                inlineMessage
                value={record.apiKey}
                oninput={(e: Event) => fieldInput('apiKey', e)}
                type="password"
                autocomplete="off"
                placeholder={editing && connectorStore.editingHasCredential
                  ? 'Leave blank to keep the current key'
                  : record.providerType === 'web_request'
                    ? 'Optional'
                    : 'Paste your key'}
                description={editing && connectorStore.editingHasCredential
                  ? 'Enter a new key only when rotating the Credential.'
                  : record.providerType === 'web_request'
                    ? 'Optional for public endpoints.'
                    : isAzureOcr
                      ? 'Required for Azure Document Intelligence.'
                      : showModels
                        ? 'Required for this provider.'
                        : ''}
                disabled={fieldsDisabled}
                error={fieldError('credential')}
              />
              {#if record.apiKey || (editing && connectorStore.editingHasCredential)}
                <Input
                  label="Credential label"
                  inlineMessage
                  value={record.credentialLabel}
                  oninput={(e: Event) => fieldInput('credentialLabel', e)}
                  autocomplete="off"
                  placeholder="e.g. Production key"
                  disabled={fieldsDisabled}
                  error={fieldError('credentialLabel')}
                />
              {/if}
              {#if saveUnavailable}
                <p class="connector-save-note">
                  Saving is not available for {provider.label} yet.
                </p>
              {/if}
              {#if generalSaveError}
                <p class="connector-connection-error" role="alert">{generalSaveError}</p>
              {/if}
            </div>
          </DialogBody>
          <div class="modal-foot connector-dialog-foot">
            <div class="modal-foot-actions connector-dialog-actions">
              <Button type="button" onclick={closeDialog}>Cancel</Button>
              <LoadingButton
                type="button"
                variant="primary"
                busy={saving}
                idle={editing ? 'Save changes' : 'Save'}
                working="Saving…"
                disabled={saveUnavailable}
                onclick={() => saveDraft()}
              >
                Save
              </LoadingButton>
              <ConfirmDialog
                bind:open={
                  () => connectorStore.pendingBaseUrl !== null,
                  (next) => {
                    if (!next) dismissPendingBaseUrl();
                  }
                }
                title="Add /openai/v1 to the Base URL?"
                description={`Foundry LLM requests go to the Base URL ending in /openai/v1. Save with ${connectorStore.pendingBaseUrl ?? ''}?`}
                action="Add and save"
                onConfirm={confirmPendingBaseUrl}
              />
            </div>
          </div>
        </div>
        {#if showModels}<ModelPanel {record} />{/if}
      </Primitive.Content>
    {/if}
  </Primitive.Portal>
</Primitive.Root>

<style>
  :global(.connector-dialog) {
    --connector-width: min(816px, calc(100vw - 32px));
    inline-size: var(--connector-width);
    max-block-size: calc(100dvh - 32px);
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 12px;
    scrollbar-color: var(--ufg3) var(--uwell);
  }
  .connector-form-panel {
    flex: 1 1 440px;
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    max-inline-size: 440px;
    max-height: none;
    transform: translateX(calc((var(--connector-width) - min(440px, calc(100vw - 32px))) / 2));
  }
  :global(.connector-dialog.with-models) .connector-form-panel {
    max-inline-size: none;
    transform: translateX(0);
  }
  @media (prefers-reduced-motion: no-preference) {
    .connector-form-panel {
      transition: transform var(--duration-menu) var(--ease-out);
    }
  }
  :global(.connector-dialog .modal-icon) {
    background: var(--uprim);
    color: var(--uprimfg);
  }

  :global(.connector-dialog .modal-body) {
    padding-block-end: 16px;
  }

  .connector-form {
    display: grid;
    gap: 16px;
  }

  .connector-connection-error {
    margin: 0;
    font:
      500 13px Urbanist,
      system-ui,
      sans-serif;
    color: var(--bad, #e85d5d);
  }

  .connector-save-note {
    margin: 0;
    font-size: 13px;
    line-height: 1.6;
    color: var(--ufg2);
  }

  .connector-dialog-foot {
    flex-direction: row;
    flex-wrap: wrap;
    justify-content: flex-end;
    align-items: center;
    gap: 12px 16px;
    padding-block: 14px 16px;
  }

  .connector-dialog-actions {
    flex: none;
  }

  .sr-only {
    position: absolute;
    inline-size: 1px;
    block-size: 1px;
    padding: 0;
    margin: -1px;
    overflow: hidden;
    clip: rect(0, 0, 0, 0);
    white-space: nowrap;
    border: 0;
  }
</style>
