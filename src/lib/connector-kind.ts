export const AZURE_FOUNDRY_PROVIDER_TYPE = 'azure_foundry';
export const AZURE_OCR_PROVIDER_TYPE = 'azure_document_intelligence';

export type FoundryConnectorKind = 'ocr' | 'llm';

export interface ConnectorWithKind {
  providerType: string;
  kind?: FoundryConnectorKind;
}

export function connectorKind(connector: ConnectorWithKind | undefined): FoundryConnectorKind | 'fused' | null {
  switch (connector?.providerType) {
    case AZURE_FOUNDRY_PROVIDER_TYPE: return connector.kind ?? 'ocr';
    case AZURE_OCR_PROVIDER_TYPE: return 'ocr';
    case 'openai':
    case 'openai_compatible': return 'llm';
    case 'web_request': return 'fused';
    default: return null;
  }
}
