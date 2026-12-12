<script lang="ts">
  import { Button, ConfirmDialog, Icon } from '$goldfin/lib/index.js';
  import { AZURE_FOUNDRY_PROVIDER_TYPE, providerByType } from './providers.js';
  import type { SavedConnector } from './api.js';
  import { openEditDialog, removeConnector } from './store.svelte.js';

  let { connector }: { connector: SavedConnector } = $props();

  const provider = $derived(providerByType(connector.providerType));
  const displayName = $derived(connector.name || provider.label);

  function hostFromUrl(url: string): string {
    try {
      return new URL(url).host;
    } catch {
      return url || '—';
    }
  }
</script>

<article class="connector-card">
  <div class="connector-card-top">
    <span class="connector-card-icon" aria-hidden="true">
      <Icon name={provider.icon} size={20} />
    </span>
    <div class="connector-card-heading od-field">
      <h3 class="connector-card-title">{connector.name || provider.label}</h3>
    </div>
    <div class="connector-card-actions">
      <Button
        type="button"
        variant="icon"
        class="connector-card-icon-btn"
        title="Edit"
        aria-label={`Edit ${displayName}`}
        onclick={() => openEditDialog(connector)}
      >
        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
          <path
            d="M11.333 2.00001a1.414 1.414 0 0 1 2 2l-8 8-2.667.667.667-2.667 8-8Z"
            stroke="currentColor"
            stroke-width="1.25"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
          <path d="M10 3.33334 12.667 6" stroke="currentColor" stroke-width="1.25" stroke-linecap="round" />
        </svg>
      </Button>
      <ConfirmDialog
        iconTrigger
        trigger="Delete"
        title={`Delete ${displayName}?`}
        description="This removes the Connector. Workflows that use it must pick another Connector first."
        action="Delete"
        tone="bad"
        icon="trash"
        onConfirm={() => removeConnector(connector.id)}
      />
    </div>
  </div>
  <p class="connector-card-desc od-clamp-2">{provider.description}</p>
  <dl class="connector-card-meta">
    <div>
      <dt>Host</dt>
      <dd>{hostFromUrl(connector.baseUrl)}</dd>
    </div>
    <div>
      <dt>Provider</dt>
      <dd>{provider.label}</dd>
    </div>
    {#if connector.providerType === AZURE_FOUNDRY_PROVIDER_TYPE}
      <div>
        <dt>Kind</dt>
        <dd>{connector.kind === 'llm' ? 'LLM' : 'OCR'}</dd>
      </div>
    {/if}
    <div>
      <dt>Credential</dt>
      <dd>{connector.credentialLabel ?? 'None'}</dd>
    </div>
  </dl>
</article>
