import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
  AZURE_OCR_PROVIDER_TYPE,
  isModelOwningProvider,
  isSavableProvider,
  providerByType
} from '../../src/lib/connectors/providers.ts';

test('Azure Foundry is savable and model-owning', () => {
  assert.equal(isSavableProvider('azure_foundry'), true);
  assert.equal(isModelOwningProvider('azure_foundry'), true);
});

test('Document Intelligence is savable without owning models', () => {
  assert.equal(isSavableProvider(AZURE_OCR_PROVIDER_TYPE), true);
  assert.equal(isModelOwningProvider(AZURE_OCR_PROVIDER_TYPE), false);
});

test('the dead azure provider type is not listed', () => {
  assert.equal(providerByType('azure').value, 'openai');
});
