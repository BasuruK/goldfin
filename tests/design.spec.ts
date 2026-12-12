import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';
import { mockConnectorApi } from './support.ts';

async function checkDesign(page: Page, snapshot: string) {
  if (process.env.GOLDFIN_VISUAL === '1') {
    await expect(page).toHaveScreenshot(snapshot, { animations: 'disabled', caret: 'hide' });
  }
  const { violations } = await new AxeBuilder({ page }).analyze();
  expect(violations.filter(({ impact }) => impact === 'serious' || impact === 'critical')).toEqual(
    []
  );
}

for (const theme of ['light', 'dark']) {
  for (const width of [375, 1280]) {
    test.describe(`${theme} at ${width}px`, () => {
      test.beforeEach(async ({ page }) => {
        await page.setViewportSize({ width, height: 800 });
        await page.emulateMedia({ reducedMotion: 'reduce' });
        await page.addInitScript((value) => localStorage.setItem('goldfin.theme', value), theme);
        await mockConnectorApi(page, {
          saved: [
            {
              id: 'c1',
              name: 'Gateway',
              providerType: 'web_request',
              baseUrl: 'https://example.com/extract',
              credentialLabel: 'Production key',
              credentialSetAt: '2026-01-01T00:00:00.000Z'
            }
          ]
        });
        await page.goto('/connectors/');
        await page.addStyleTag({
          content:
            '*, *::before, *::after { animation: none !important; transition: none !important; }'
        });
        await expect(page.locator('body')).toHaveAttribute('data-theme', theme);
        await expect(page.getByRole('heading', { name: 'Gateway', exact: true })).toBeVisible();
        await page.evaluate(() => document.fonts.ready);
      });

      test('Connector list accessibility and appearance', async ({ page }) => {
        await checkDesign(page, `connectors-${theme}-${width}.png`);
      });

      test('Add connector dialog accessibility and keyboard interaction', async ({ page }) => {
        const addButton = page.getByRole('button', { name: 'Add connector', exact: true });
        await addButton.focus();
        await expect(addButton).toBeFocused();
        await page.keyboard.press('Enter');
        const dialog = page.getByRole('dialog');
        await expect(dialog).toBeVisible();
        await checkDesign(page, `add-connector-${theme}-${width}.png`);
        await page.keyboard.press('Escape');
        await expect(dialog).toBeHidden();
        await expect(addButton).toBeFocused();
      });
    });
  }
}
