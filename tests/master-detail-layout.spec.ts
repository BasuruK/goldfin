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
    await toggle.click();
  }

  await expect(sidebar).toBeVisible();
  await expect(main).toBeVisible();
  await expect(toggle).toBeVisible();

  const resize = layout.getByRole('button', { name: 'Resize configuration panel' });
  const handle = await boxOf(resize);
  const initial = await boxOf(sidebar);
  await page.mouse.move(handle.x + 5, handle.y + 100);
  await page.mouse.down();
  await page.mouse.move(handle.x + 45, handle.y + 100);
  await page.mouse.up();
  const sidebarBox = await boxOf(sidebar);
  expect(sidebarBox.width).toBe(initial.width + 40);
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
  await expect(sidebar).toBeVisible();
  await expect(sidebar.locator('.master-detail-sidebar-body')).toBeHidden();

  const railBox = await boxOf(sidebar);
  const collapsedMainBox = await boxOf(main);
  const expandBox = await boxOf(layout.getByRole('button', { name: 'Expand side panel' }));
  expect(railBox.width).toBeCloseTo(20);
  expect(
    Math.abs(expandBox.y + expandBox.height / 2 - railBox.y - railBox.height / 2)
  ).toBeLessThan(2);
  expect(expandBox.x + expandBox.width / 2).toBeCloseTo(railBox.x + railBox.width / 2);
  expect(railBox.height).toBeCloseTo(sidebarBox.height);
  expect(expandBox.x).toBeGreaterThan(railBox.x);
  expect(expandBox.x + expandBox.width).toBeLessThan(railBox.x + railBox.width);
  expect(collapsedMainBox.width).toBeCloseTo(
    expandedMainWidth + expandedSidebarWidth - railBox.width
  );

  await clickToggle();
  await expect(layout).toHaveAttribute('data-panel-collapsed', 'false');

  const restoredSidebar = await boxOf(sidebar);
  const restoredMain = await boxOf(main);
  await expect(sidebar.locator('.master-detail-sidebar-body')).toBeVisible();
  expect(restoredSidebar.x).toBeLessThan(restoredMain.x);
  expect(restoredSidebar.width).toBeLessThan(restoredMain.width);
}

async function assertMobileMasterDetailDoesNotOverflow(page: Page) {
  const layout = page.locator('.master-detail-layout');
  await expect(layout).toBeVisible();
  expect(await layout.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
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
    await page.getByRole('button', { name: 'OCR', exact: true }).click();
    await assertDesktopMasterDetailGeometry(page);

    const resize = page.getByRole('button', { name: 'Resize configuration panel' });
    const sidebar = page.locator('.master-detail-sidebar');
    await resize.press('End');
    expect((await boxOf(sidebar)).width).toBeCloseTo(600);
    await page.setViewportSize({ width: 900, height: 900 });
    const clamped = (await boxOf(sidebar)).width;
    expect(clamped).toBeLessThan(600);
    await resize.press('ArrowLeft');
    expect((await boxOf(sidebar)).width).toBeCloseTo(clamped - 16);
    await resize.press('End');
    expect((await boxOf(sidebar)).width).toBeCloseTo(clamped);
    await page.setViewportSize({ width: 1280, height: 900 });
    await resize.press('End');
    expect((await boxOf(sidebar)).width).toBeCloseTo(600);
  });

  test('workflows workbench orders Node, Result, then Probe', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.route('**/api/v1/connectors', async (route) => {
      if (route.request().method() === 'GET') {
        return route.fulfill({ json: { connectors: [azureConnector, llmConnector] } });
      }
      return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
    });
    await page.route('**/api/v1/prompts', async (route) => {
      if (route.request().method() === 'GET') {
        return route.fulfill({ json: { prompts: [invoices] } });
      }
      return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
    });
    await page.route('**/api/v1/workflows', async (route) => {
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

  test('the Prompt editor uses the full workspace', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await mockPromptListApi(page, [invoices]);
    await page.goto('/prompts/editor/?id=p1');
    await expect(page.getByRole('complementary')).toHaveCount(0);
    await expect(page.getByLabel('System instructions')).toBeVisible();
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
      await page.route('**/api/v1/workflows', async (route) => {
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
        expect(
          await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1)
        ).toBe(true);
        return;
      }
      if (path === '/prompts/') {
        await page.getByRole('link', { name: 'Invoices' }).click();
        const editor = page.locator('.prompts-page');
        await expect(editor).toBeVisible();
        expect(await editor.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
        return;
      }
      if (path === '/playground/') {
        await page.getByRole('button', { name: 'LLM', exact: true }).click();
      }
      await assertMobileMasterDetailDoesNotOverflow(page);
    });
  }
});
