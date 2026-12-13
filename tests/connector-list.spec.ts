import { expect, test } from '@playwright/test';
import { mockConnectorApi } from './support.ts';

test('search, kind filters, and sorting work together on the Connector cards', async ({ page }) => {
  await mockConnectorApi(page, {
    saved: [
      {
        id: '1',
        name: 'Zebra',
        providerType: 'azure_foundry',
        kind: 'ocr',
        baseUrl: 'https://ocr.example'
      },
      {
        id: '2',
        name: 'Atlas',
        providerType: 'azure_foundry',
        kind: 'ocr',
        baseUrl: 'https://atlas.example'
      },
      {
        id: '3',
        name: 'Cedar',
        providerType: 'azure_foundry',
        kind: 'llm',
        baseUrl: 'https://llm.example'
      },
      { id: '4', name: 'Gateway', providerType: 'web_request', baseUrl: 'https://gateway.example' }
    ]
  });
  await page.goto('/connectors/');

  const search = page.getByRole('searchbox', { name: 'Search Connectors' });
  const cards = page.getByRole('article').getByRole('heading');
  const count = page.getByRole('status').filter({ hasText: /\d+ Connectors$/ });
  await expect(cards).toHaveText(['Zebra', 'Atlas', 'Cedar', 'Gateway']);
  await search.fill(' atlas ');
  await expect(cards).toHaveText(['Atlas']);
  await search.fill('AZURE FOUNDRY');
  await expect(cards).toHaveText(['Zebra', 'Atlas', 'Cedar']);

  await page.getByRole('button', { name: 'Filter by kind' }).click();
  await page.getByRole('option', { name: 'OCR', exact: true }).click();
  await expect(cards).toHaveText(['Zebra', 'Atlas']);
  await expect(count).toHaveText('Showing 2 of 4 Connectors');
  const sort = page.getByRole('button', { name: 'Sort by' });
  await sort.click();
  await page.getByRole('option', { name: 'Name A–Z' }).click();
  await expect(cards).toHaveText(['Atlas', 'Zebra']);

  await search.fill('Gateway');
  await expect(page.getByRole('heading', { name: 'No matching Connectors' })).toBeVisible();
  await page.getByRole('button', { name: 'Clear filters' }).click();
  await expect(search).toBeFocused();
  await expect(cards).toHaveText(['Atlas', 'Cedar', 'Gateway', 'Zebra']);
  await expect(count).toHaveText('4 Connectors');
  await sort.click();
  await page.getByRole('option', { name: 'Name Z–A' }).click();
  await expect(cards).toHaveText(['Zebra', 'Gateway', 'Cedar', 'Atlas']);
  await search.fill('llm');
  await expect(cards).toHaveText(['Cedar']);
});
