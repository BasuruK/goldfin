import { expect, test, type Page } from '@playwright/test';
import { boxOf, mockConnectorApi, mockLlmApi, mockOcrApi, mockPromptListApi } from './support.ts';

const llmConnector = {
  id: 'llm-1',
  name: 'Fixture LLM',
  providerType: 'openai',
  baseUrl: 'https://api.openai.com/v1',
  llmApiMode: 'responses',
  credentialLabel: 'Fixture key',
  models: [{ id: 'gpt-test', enabled: true }]
};

const azureConnector = {
  id: 'ocr-1',
  name: 'Fixture OCR',
  providerType: 'azure_document_intelligence',
  baseUrl: 'https://ocr.example.cognitiveservices.azure.com',
  apiVersion: '2024-11-30',
  credentialLabel: 'Fixture key'
};

const invoices = {
  id: 'p1',
  name: 'Invoices',
  createdAt: '2026-01-01T00:00:00Z',
  latestVersion: {
    id: 'v3',
    version: 3,
    content: 'Extract the total.',
    createdAt: '2026-01-01T00:00:00Z'
  }
};

async function assertDesktopMasterDetailGeometry(page: Page) {
  const layout = page.locator('.master-detail-layout');
  const sidebar = layout.locator('.master-detail-sidebar');
  const main = layout.locator('.master-detail-main');
  const toggle = layout.getByRole('button', { name: /side panel/i });

  async function clickToggle() {
    await layout.locator('.master-detail-toggle').evaluate(node => (node as HTMLButtonElement).click());
  }

  await expect(sidebar).toBeVisible();
  await expect(main).toBeVisible();
  await expect(toggle).toBeVisible();

  const sidebarBox = await boxOf(sidebar);
  const mainBox = await boxOf(main);
  const toggleBox = await boxOf(toggle);

  expect(sidebarBox.x).toBeLessThan(mainBox.x);
  expect(sidebarBox.width).toBeLessThan(mainBox.width);

  const boundary = sidebarBox.x + sidebarBox.width;
  const toggleCenter = toggleBox.x + toggleBox.width / 2;
  expect(Math.abs(toggleCenter - boundary)).toBeLessThan(24);

  const expandedMainWidth = mainBox.width;
  const expandedSidebarWidth = sidebarBox.width;

  await clickToggle();
  await expect(layout).toHaveAttribute('data-panel-collapsed', 'true');
  await expect(sidebar).toBeHidden();

  const collapsedMainBox = await boxOf(main);
  expect(collapsedMainBox.width).toBeGreaterThan(expandedMainWidth + expandedSidebarWidth - 8);

  await clickToggle();
  await expect(layout).toHaveAttribute('data-panel-collapsed', 'false');

  const restoredSidebar = await boxOf(sidebar);
  const restoredMain = await boxOf(main);
  expect(restoredSidebar.x).toBeLessThan(restoredMain.x);
  expect(restoredSidebar.width).toBeLessThan(restoredMain.width);
}

async function assertMobileMasterDetailDoesNotOverflow(page: Page) {
  const layout = page.locator('.master-detail-layout');
  await expect(layout).toBeVisible();
  expect(
    await layout.evaluate(el => el.scrollWidth <= el.clientWidth + 1)
  ).toBe(true);
}

test.describe('master-detail column order', () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  test.beforeEach(async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('goldfin.sidebar', 'collapsed'));
  });

  test('playground keeps config on the left and workspace on the right', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await mockConnectorApi(page, { saved: [azureConnector, llmConnector] });
    await mockPromptListApi(page, [invoices]);
    await mockLlmApi(page);
    await mockOcrApi(page);
    await page.goto('/playground/');
    await assertDesktopMasterDetailGeometry(page);
  });

  test('workflows workbench orders Node, Result, then Probe', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.route('**/api/v1/connectors', async route => {
      if (route.request().method() === 'GET') {
        return route.fulfill({ json: { connectors: [azureConnector, llmConnector] } });
      }
      return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
    });
    await page.route('**/api/v1/prompts', async route => {
      if (route.request().method() === 'GET') {
        return route.fulfill({ json: { prompts: [invoices] } });
      }
      return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
    });
    await page.route('**/api/v1/workflows', async route => {
      if (route.request().method() === 'GET') {
        return route.fulfill({
          json: {
            workflows: [
              {
                id: 'w1',
                name: 'Invoices',
                nodes: [
                  { id: 'n1', name: 'OCR', connectorId: 'ocr-1', inputNodeIds: [] },
                  { id: 'n2', name: 'Extract', connectorId: 'llm-1', inputNodeIds: ['n1'] }
                ],
                createdAt: '2026-01-01T00:00:00Z',
                updatedAt: '2026-01-01T00:00:00Z'
              }
            ]
          }
        });
      }
      return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
    });
    await page.goto('/workflows/?graph=w1');
    const node = page.getByRole('heading', { name: 'Invoices', level: 2 });
    const result = page.getByRole('heading', { name: 'Result', exact: true });
    const probe = page.getByRole('heading', { name: 'Probe', exact: true });
    const nodeBox = await boxOf(node);
    const resultBox = await boxOf(result);
    const probeBox = await boxOf(probe);
    expect(nodeBox.x).toBeLessThan(resultBox.x);
    expect(resultBox.x).toBeLessThan(probeBox.x);
  });

  test('prompts keeps library on the left and editor on the right', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await mockPromptListApi(page, [invoices]);
    await page.goto('/prompts/');
    await assertDesktopMasterDetailGeometry(page);
  });
});

test.describe('master-detail mobile stack', () => {
  test.use({ viewport: { width: 375, height: 720 } });

  for (const path of ['/playground/', '/workflows/', '/prompts/'] as const) {
    test(`${path} stacks without horizontal overflow`, async ({ page }) => {
      await page.emulateMedia({ reducedMotion: 'reduce' });
      await page.addInitScript(() => localStorage.setItem('goldfin.sidebar', 'expanded'));
      await mockConnectorApi(page, { saved: [azureConnector, llmConnector] });
      await mockPromptListApi(page, [invoices]);
      await mockLlmApi(page);
      await mockOcrApi(page);
      await page.route('**/api/v1/workflows', async route => {
        if (route.request().method() === 'GET') {
          return route.fulfill({
            json: {
              workflows: [
                {
                  id: 'w1',
                  name: 'Invoices',
                  nodes: [{ id: 'n1', name: 'OCR', connectorId: 'ocr-1', inputNodeIds: [] }],
                  createdAt: '2026-01-01T00:00:00Z',
                  updatedAt: '2026-01-01T00:00:00Z'
                }
              ]
            }
          });
        }
        return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
      });
      await page.goto(path === '/workflows/' ? '/workflows/?graph=w1' : path);
      if (path === '/workflows/') {
        await expect(page.getByRole('heading', { name: 'Invoices', level: 2 })).toBeVisible();
        expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1)).toBe(true);
        return;
      }
      await assertMobileMasterDetailDoesNotOverflow(page);
    });
  }
});