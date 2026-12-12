import type { FoundryConnectorKind } from '../connector-kind.ts';
import { DEFAULT_PROVIDER_TYPE, type ProviderType, defaultLlmApiMode, type LlmApiMode } from './providers.ts';

/**
 * Key of the pre-API on-device Connector store, which held plaintext Credentials.
 * Nothing reads it; it is only cleared (ADR 0013). Drafts below live in memory only.
 */
const STORAGE_KEY = 'goldfin.connectors.v1';

export interface ConnectorModel {
  id: string;
  enabled: boolean;
  source: 'manual' | 'discovered';
  verified?: boolean;
}

/** In-memory Connector draft for the dialog. `apiKey` holds the draft Credential and exists only until Save sends it to the API; it is never persisted (ADR 0005). */
export interface ConnectorRecord {
  id: string;
  providerType: ProviderType;
  kind: FoundryConnectorKind;
  name: string;
  baseUrl: string;
  apiKey: string;
  credentialLabel: string;
  apiVersion: string;
  llmApiMode: LlmApiMode;
  models: ConnectorModel[];
  catalogState: 'idle' | 'ready';
  catalogMessage: string;
}

/** Clears the legacy store on every load; the Credentials in it must not stay at rest. */
export function clearLegacyConnectors(): void {
  try {
    globalThis.localStorage.removeItem(STORAGE_KEY);
  } catch {
    // Storage is unavailable, so there is nothing to clear.
  }
}

export function createEmptyConnector(providerType: ProviderType = DEFAULT_PROVIDER_TYPE): ConnectorRecord {
  return {
    id: crypto.randomUUID(),
    providerType,
    kind: 'ocr',
    name: '',
    baseUrl: '',
    apiKey: '',
    credentialLabel: '',
    apiVersion: '',
    llmApiMode: defaultLlmApiMode(providerType),
    models: [],
    catalogState: 'ready',
    catalogMessage: ''
  };
}
