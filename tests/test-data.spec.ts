import { expect, test, type Page } from '@playwright/test';

interface Dataset {
  id: string;
  name: string;
  createdAt: string;
  documentCount: number;
}

const CREATED_AT = '2026-01-01T00:00:00Z';

const invoices: Dataset = { id: 'd1', name: 'Invoices', createdAt: CREATED_AT, documentCount: 12 };
const receipts: Dataset = { id: 'd2', name: 'Receipts', createdAt: CREATED_AT, documentCount: 0 };

/** Serves the Dataset list; returns every create payload it received. */
async function mockDatasetApi(page: Page, saved: Dataset[] = []) {
  const datasets = [...saved];
  const posts: unknown[] = [];
  await page.route('**/api/v1/datasets', async (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { datasets } });
    const body = route.request().postDataJSON() as { name: string };
    posts.push(body);
    const id = `new-${posts.length}`;
    const created = { id, name: body.name.trim(), createdAt: CREATED_AT, documentCount: 0 };
    datasets.push(created);
    return route.fulfill({ status: 201, json: created });
  });
  return posts;
}

test('the page lists each Dataset with its name and Document count', async ({ page }) => {
  await mockDatasetApi(page, [invoices, receipts]);
  await page.goto('/evaluations/test-data/');
  const table = page.getByRole('table', { name: 'Datasets' });
  await expect(table.getByRole('row', { name: 'Invoices 12' })).toBeVisible();
  await expect(table.getByRole('row', { name: 'Receipts 0' })).toBeVisible();
});

test('with no Datasets the page explains what one is for and offers to create one', async ({
  page
}) => {
  await mockDatasetApi(page);
  await page.goto('/evaluations/test-data/');
  await expect(page.getByRole('heading', { name: 'No Datasets yet' })).toBeVisible();
  await expect(page.getByText('a named collection of Documents')).toBeVisible();
  await expect(page.getByRole('button', { name: 'New Dataset' })).toBeVisible();
});

test('at 375px the longest unbroken name wraps inside its row', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 800 });
  const name = 'W'.repeat(80);
  await mockDatasetApi(page, [{ ...invoices, name }]);
  await page.goto('/evaluations/test-data/');
  const header = page.getByRole('rowheader', { name });
  await expect(header).toBeInViewport({ ratio: 1 });
  // The table clips what overflows it, so the page's own width would not show a name cut off.
  expect(await header.evaluate((cell) => cell.scrollWidth - cell.clientWidth)).toBe(0);
});

test('the page says it is loading until the list arrives, not that there are none', async ({
  page
}) => {
  const reply = Promise.withResolvers<void>();
  await page.route('**/api/v1/datasets', async (route) => {
    await reply.promise;
    await route.fulfill({ json: { datasets: [invoices] } });
  });
  await page.goto('/evaluations/test-data/');
  await expect(page.getByRole('status').filter({ hasText: 'Loading Datasets…' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'No Datasets yet' })).toBeHidden();
  reply.resolve();
  await expect(page.getByRole('row', { name: 'Invoices 12' })).toBeVisible();
});

async function openNewDataset(page: Page) {
  await page.getByRole('button', { name: 'New Dataset' }).click();
  return page.getByRole('dialog', { name: 'New Dataset' });
}

test('creating a Dataset sends its name and adds it to the list', async ({ page }) => {
  const posts = await mockDatasetApi(page, [invoices]);
  await page.goto('/evaluations/test-data/');
  const dialog = await openNewDataset(page);
  await dialog.getByLabel('Dataset name').fill('  Contracts  ');
  await dialog.getByRole('button', { name: 'Create' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('row', { name: 'Contracts 0' })).toBeVisible();
  await expect(page.getByRole('row', { name: 'Invoices 12' })).toBeVisible();
  // The server trims and counts the name, so it is sent as typed.
  expect(posts).toEqual([{ name: '  Contracts  ' }]);
  await expect((await openNewDataset(page)).getByLabel('Dataset name')).toHaveValue('');
});

test('a refused name shows the server message and keeps the draft to correct', async ({ page }) => {
  await mockDatasetApi(page);
  const refused = 'Enter a Dataset name of 1 to 80 characters.';
  const posts: unknown[] = [];
  await page.route('**/api/v1/datasets', async (route) => {
    if (route.request().method() === 'GET') return route.fallback();
    posts.push(route.request().postDataJSON());
    if (posts.length > 1) return route.fallback();
    return route.fulfill({ status: 400, json: { message: refused } });
  });
  await page.goto('/evaluations/test-data/');
  const dialog = await openNewDataset(page);
  // 81 runes are 162 UTF-16 units: a maxlength would have cut this before the server saw it.
  const tooLong = '📄'.repeat(81);
  await dialog.getByLabel('Dataset name').fill(tooLong);
  await dialog.getByRole('button', { name: 'Create' }).click();
  await expect(dialog.getByRole('alert')).toHaveText(refused);
  await expect(dialog.getByLabel('Dataset name')).toHaveValue(tooLong);
  expect(posts).toEqual([{ name: tooLong }]);

  await dialog.getByLabel('Dataset name').fill('Contracts');
  await dialog.getByRole('button', { name: 'Create' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('row', { name: 'Contracts 0' })).toBeVisible();
});

test('a create sends once, and its late reply leaves a reopened dialog alone', async ({ page }) => {
  const posts = await mockDatasetApi(page);
  const reply = Promise.withResolvers<void>();
  await page.route('**/api/v1/datasets', async (route) => {
    if (route.request().method() === 'POST') await reply.promise;
    await route.fallback();
  });
  await page.goto('/evaluations/test-data/');
  const dialog = await openNewDataset(page);
  const name = dialog.getByLabel('Dataset name');
  await name.fill('Contracts');
  await name.press('Enter');
  await expect(dialog.getByRole('button', { name: 'Creating…' })).toBeDisabled();
  await name.press('Enter');
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await openNewDataset(page);
  await name.fill('Statements');
  reply.resolve();
  // The open dialog hides the page from the accessibility tree.
  await expect(page.getByRole('row', { name: 'Contracts 0', includeHidden: true })).toBeVisible();
  // A closing dialog stays in the page while it animates, so visibility alone would still pass.
  await expect(dialog).toHaveAttribute('data-state', 'open');
  await expect(name).toHaveValue('Statements');
  expect(posts).toEqual([{ name: 'Contracts' }]);
});

test('a load failure shows the error and Retry loads the list', async ({ page }) => {
  let calls = 0;
  await page.route('**/api/v1/datasets', async (route) => {
    calls += 1;
    if (calls === 1) {
      return route.fulfill({ status: 503, json: { message: 'Could not load Datasets.' } });
    }
    return route.fulfill({ json: { datasets: [invoices] } });
  });
  await page.goto('/evaluations/test-data/');
  await expect(page.getByRole('alert')).toHaveText('Goldfin is unavailable right now. Try again.');
  await expect(page.getByRole('heading', { name: 'No Datasets yet' })).toBeHidden();
  // A create now could be overwritten by the list reply, so it waits for the list.
  await expect(page.getByRole('button', { name: 'New Dataset' })).toBeHidden();
  await page.getByRole('button', { name: 'Retry' }).click();
  await expect(page.getByRole('row', { name: 'Invoices 12' })).toBeVisible();
  await expect(page.getByRole('alert')).toBeHidden();
});

test('a list reply from an earlier visit does not replace a newer one', async ({ page }) => {
  const reply = Promise.withResolvers<void>();
  let calls = 0;
  await page.route('**/api/v1/datasets', async (route) => {
    calls += 1;
    if (calls > 1) return route.fulfill({ json: { datasets: [invoices] } });
    await reply.promise;
    return route.fulfill({ json: { datasets: [receipts] } });
  });
  await page.goto('/evaluations/test-data/');
  const nav = page.getByRole('navigation', { name: 'Primary' });
  await nav.getByRole('link', { name: 'Tests & Evals' }).click();
  await nav.getByRole('link', { name: 'Test Data' }).click();
  await expect(page.getByRole('row', { name: 'Invoices 12' })).toBeVisible();
  const late = page.waitForEvent('requestfinished');
  reply.resolve();
  await late;
  await expect(page.getByRole('row', { name: 'Receipts 0' })).toBeHidden();
  await expect(page.getByRole('row', { name: 'Invoices 12' })).toBeVisible();
});

test('a Dataset can be created by keyboard alone and focus returns to the trigger', async ({
  page
}) => {
  const posts = await mockDatasetApi(page);
  await page.goto('/evaluations/test-data/');
  const trigger = page.getByRole('button', { name: 'New Dataset' });
  await trigger.focus();
  await page.keyboard.press('Enter');
  const name = page.getByRole('dialog', { name: 'New Dataset' }).getByLabel('Dataset name');
  await expect(name).toBeFocused();
  await page.keyboard.type('Contracts');
  await page.keyboard.press('Enter');
  await expect(page.getByRole('row', { name: 'Contracts 0' })).toBeVisible();
  await expect(trigger).toBeFocused();
  expect(posts).toEqual([{ name: 'Contracts' }]);
});
