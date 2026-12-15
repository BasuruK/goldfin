import { expect, test, type Page, type Request } from '@playwright/test';

interface PromptVersion {
  id: string;
  version: number;
  content: string;
  createdAt: string;
}

interface Prompt {
  id: string;
  name: string;
  createdAt: string;
  color?: string;
  latestVersion?: PromptVersion;
}

const CREATED_AT = '2026-01-01T00:00:00Z';

const invoices: Prompt = {
  id: 'p1',
  name: 'Invoices',
  createdAt: CREATED_AT,
  latestVersion: { id: 'v3', version: 3, content: 'Extract the total.', createdAt: CREATED_AT }
};

function promptVersion(version: number, content: string): PromptVersion {
  return { id: `v${version}`, version, content, createdAt: CREATED_AT };
}

/** Serves list, create, edit and delete from in-memory Prompts; returns every write it received. */
async function mockPromptApi(
  page: Page,
  saved: Prompt[] = [],
  options: { failFirstCreate?: boolean } = {}
) {
  const prompts = structuredClone(saved);
  let failCreate = options.failFirstCreate === true;
  const writes: { method: string; path: string; body: unknown }[] = [];
  const record = (request: Request) => {
    const body = JSON.parse(request.postData() ?? 'null') as {
      name?: string;
      color?: string;
      content: string;
    };
    writes.push({ method: request.method(), path: new URL(request.url()).pathname, body });
    return body;
  };
  await page.route('**/api/v1/prompts', async (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { prompts } });
    const body = record(route.request());
    if (failCreate) {
      failCreate = false;
      return route.fulfill({ status: 503, json: { message: 'Could not save the Prompt.' } });
    }
    const prompt: Prompt = {
      id: `p${prompts.length + 1}`,
      name: body.name ?? '',
      createdAt: CREATED_AT,
      latestVersion: promptVersion(1, body.content)
    };
    prompts.push(prompt);
    return route.fulfill({ status: 201, json: prompt });
  });
  await page.route('**/api/v1/prompts/*', async (route) => {
    const body = record(route.request());
    const target = prompts.find((p) => route.request().url().endsWith(`/${p.id}`));
    if (!target) return route.fulfill({ status: 404, json: { message: 'Prompt not found.' } });
    if (route.request().method() === 'DELETE') {
      prompts.splice(prompts.indexOf(target), 1);
      return route.fulfill({ status: 204 });
    }
    target.name = body.name ?? target.name;
    if (body.color) target.color = body.color;
    return route.fulfill({ json: target });
  });
  return writes;
}

async function selectSaved(page: Page, label: string) {
  await page.getByRole('link', { name: label, exact: true }).click();
}

test('a new Prompt asks for a name and opens the saved entry', async ({ page }) => {
  const writes = await mockPromptApi(page);
  await page.goto('/prompts/');
  await page.getByRole('button', { name: 'New prompt' }).click();
  await page.getByLabel('System instructions').fill('Extract the total.');
  await page.getByRole('button', { name: 'Save prompt' }).click();
  await page.getByLabel('Prompt name').fill('Invoices');
  await page.getByRole('button', { name: 'Create prompt' }).click();
  await expect(page).toHaveURL(/prompts\/editor\/\?id=p1/);
  await page.reload();
  await expect(page.getByLabel('System instructions')).toHaveValue('Extract the total.');
  expect(writes).toEqual([
    {
      method: 'POST',
      path: '/api/v1/prompts',
      body: { name: 'Invoices', content: 'Extract the total.' }
    }
  ]);
});

test('editing creates a separate Prompt and leaves the original untouched', async ({ page }) => {
  const writes = await mockPromptApi(page, [invoices]);
  await page.goto('/prompts/editor/?id=p1');
  await expect(page.getByLabel('System instructions')).toHaveValue('Extract the total.');
  await page.getByLabel('System instructions').fill('Updated.');
  await page.getByRole('button', { name: 'Save as new prompt' }).click();
  await expect(page.getByLabel('Prompt name')).toHaveValue('Invoices');
  await expect(page.getByRole('alertdialog')).toContainText('Invoices_v2');
  await page.getByRole('button', { name: 'Cancel' }).click();
  expect(writes).toHaveLength(0);
  await page.getByRole('button', { name: 'Save as new prompt' }).click();
  await page.getByRole('button', { name: 'Create prompt' }).click();
  await expect(page).toHaveURL(/editor\/\?id=p2/);
  expect(writes).toEqual([
    { method: 'POST', path: '/api/v1/prompts', body: { name: 'Invoices_v2', content: 'Updated.' } }
  ]);
  await page.getByRole('link', { name: /Prompt library/ }).click();
  await expect(page.getByRole('link', { name: 'Invoices_v2' })).toBeVisible();
  await selectSaved(page, 'Invoices');
  await expect(page.getByLabel('System instructions')).toHaveValue('Extract the total.');
});

test('a failed copy retains the custom name and draft for retry', async ({ page }) => {
  const writes = await mockPromptApi(page, [invoices], { failFirstCreate: true });
  await page.goto('/prompts/editor/?id=p1');
  await page.getByLabel('System instructions').fill('Updated.');
  await page.getByRole('button', { name: 'Save as new prompt' }).click();
  await page.getByLabel('Prompt name').fill('Receipts');
  await page.getByRole('button', { name: 'Create prompt' }).click();
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(page.getByLabel('Prompt name')).toHaveValue('Receipts');
  await page.getByRole('button', { name: 'Create prompt' }).click();
  await expect(page).toHaveURL(/editor\/\?id=p2/);
  expect(writes).toEqual(
    Array(2).fill({
      method: 'POST',
      path: '/api/v1/prompts',
      body: { name: 'Receipts', content: 'Updated.' }
    })
  );
});

test('library filters names and instructions and links to the latest version', async ({ page }) => {
  await mockPromptApi(page, [
    invoices,
    { ...invoices, id: 'p2', name: 'Receipts', latestVersion: promptVersion(1, 'List tax codes.') },
    { ...invoices, id: 'p3', name: 'Purchase orders' },
    { ...invoices, id: 'p4', name: 'Delivery notes' }
  ]);
  await page.goto('/prompts/');
  const cards = page.getByRole('list', { name: 'Prompt library' }).getByRole('link');
  await expect(cards).toHaveCount(4);
  const search = page.getByRole('searchbox', { name: 'Search prompts' });
  await search.fill('  INVOI  ');
  await expect(cards).toHaveText(['Invoices']);
  await search.fill('nothing matches');
  await page.getByRole('button', { name: 'Clear search' }).click();
  await expect(cards).toHaveCount(4);
  await search.fill('tax codes');
  await expect(cards).toHaveText(['Receipts']);
  await cards.click();
  await expect(page).toHaveURL(/prompts\/editor\/\?id=p2/);
  await page.reload();
  await expect(page.getByLabel('System instructions')).toHaveValue('List tax codes.');
  await page.getByLabel('System instructions').fill('Unsaved draft');
  page.once('dialog', (dialog) => dialog.dismiss());
  await page.getByRole('link', { name: /Prompt library/ }).click();
  await expect(page.getByLabel('System instructions')).toHaveValue('Unsaved draft');
});

test('missing prompt cannot be saved over another prompt', async ({ page }) => {
  await mockPromptApi(page, [invoices]);
  await page.goto('/prompts/editor/?id=missing');
  await expect(page.getByRole('alert')).toContainText('no longer available');
  await expect(page.getByRole('button', { name: 'Save prompt' })).toHaveCount(0);
});

test('long names fit on mobile and a prompt without versions opens blank', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 800 });
  const name = 'A'.repeat(80);
  await mockPromptApi(page, [invoices, { id: 'p2', name, createdAt: CREATED_AT }]);
  await page.goto('/prompts/');
  await selectSaved(page, 'Invoices');
  await expect(page.getByLabel('System instructions')).toHaveValue('Extract the total.');
  await page.getByRole('link', { name: /Prompt library/ }).click();
  await expect(page.getByRole('link', { name })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(
    true
  );
  await selectSaved(page, name);
  await expect(page.getByRole('heading', { name })).toBeVisible();
  await expect(page.getByLabel('System instructions')).toHaveValue('');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(
    true
  );
});

test('compact prompt cards preview, cancel and persist name and color without a version', async ({
  page
}) => {
  const writes = await mockPromptApi(page, [
    invoices,
    { ...invoices, id: 'p2', name: 'Master' },
    { ...invoices, id: 'p3', name: 'Supplier instructions' }
  ]);
  await page.goto('/prompts/');
  const link = page.getByRole('link', { name: 'Invoices', exact: true });
  const card = page.locator('.card').filter({ has: link });
  const edit = page.getByRole('button', { name: 'Edit Invoices' });
  await expect(card).toBeVisible();
  expect((await card.boundingBox())!.width).toBeLessThanOrEqual(125);
  expect((await card.boundingBox())!.height).toBe(103);
  await card.hover();
  const text = (await link.boundingBox())!;
  const art = (await card.locator('.art').boundingBox())!;
  const tile = (await card.boundingBox())!;
  for (const item of [art, text])
    expect(item.x + item.width / 2).toBeCloseTo(tile.x + tile.width / 2, 0);
  const pencil = (await edit.boundingBox())!;
  const trash = (await page.getByRole('button', { name: 'Delete Invoices' }).boundingBox())!;
  expect(pencil.x - text.x - text.width).toBeCloseTo(2, 0);
  expect(trash.y).toBeCloseTo((await card.boundingBox())!.y + 3, 0);
  const name = page.getByLabel('Prompt name');
  const color = page.getByLabel('Prompt color');
  await edit.click();
  await expect(name).toBeFocused();
  await name.fill('Discarded');
  await name.press('Escape');
  await expect(name).toBeHidden();
  await expect(edit).toBeFocused();
  expect(writes).toHaveLength(0);
  await edit.click();
  await name.fill('Receipts');
  await color.fill('#008855');
  await expect(card).toHaveCSS('--ink', '#008855');
  const popup = page.getByRole('dialog', { name: 'Edit prompt' });
  const bounds = (await popup.boundingBox())!;
  expect(bounds.y + bounds.height).toBeLessThan((await card.boundingBox())!.y);
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByRole('link', { name: 'Receipts' })).toBeVisible();
  expect(writes).toEqual([
    { method: 'PATCH', path: '/api/v1/prompts/p1', body: { name: 'Receipts', color: '#008855' } }
  ]);
  await page.reload();
  await expect(page.getByRole('link', { name: 'Receipts' })).toHaveCSS('--ink', '#008855');
  await page.setViewportSize({ width: 375, height: 800 });
  await page.getByRole('button', { name: 'Edit Receipts' }).click();
  await expect(name).toBeFocused();
  const mobile = (await popup.boundingBox())!;
  expect(mobile.x).toBeGreaterThanOrEqual(0);
  expect(mobile.x + mobile.width).toBeLessThanOrEqual(375);
  await color.fill('#ff8800');
  await name.press('Enter');
  await expect(name).toBeHidden();
  expect(writes[1]?.body).toEqual({ color: '#ff8800' });
  await selectSaved(page, 'Receipts');
  await expect(page.getByLabel('System instructions')).toHaveValue('Extract the total.');
});

test('deletion requires confirmation and removes only the selected prompt', async ({ page }) => {
  const writes = await mockPromptApi(page, [invoices, { ...invoices, id: 'p2', name: 'Receipts' }]);
  await page.goto('/prompts/');
  const remove = page.getByRole('button', { name: 'Delete Invoices' });
  await remove.click();
  const dialog = page.getByRole('alertdialog', { name: 'Delete this Prompt?' });
  await expect(dialog).toContainText('all its saved versions');
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(dialog).toBeHidden();
  expect(writes).toHaveLength(0);
  await remove.click();
  await dialog.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(remove).toHaveCount(0);
  expect(writes).toEqual([{ method: 'DELETE', path: '/api/v1/prompts/p1', body: null }]);
  await page.reload();
  await expect(page.getByRole('link', { name: 'Receipts' })).toBeVisible();
  await expect(remove).toHaveCount(0);
});

test('an in-use prompt stays in the library and the dialog names the Workflow', async ({
  page
}) => {
  await mockPromptApi(page, [invoices]);
  await page.route('**/api/v1/prompts/p1', (route) =>
    route.fulfill({
      status: 409,
      json: { message: 'Remove this Prompt from these Workflows before deleting it: Master1' }
    })
  );
  await page.goto('/prompts/');
  await page.getByRole('button', { name: 'Delete Invoices' }).click();
  const dialog = page.getByRole('alertdialog');
  await dialog.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(dialog.getByRole('alert')).toContainText('Master1');
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(page.getByRole('link', { name: 'Invoices' })).toBeVisible();
});

test('Raw and Preview fill the available Prompt editor space', async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  await mockPromptApi(page, [invoices]);
  await page.goto('/prompts/editor/?id=p1');
  const field = page.locator('.prompt-editor-field');
  await page.getByLabel('System instructions').fill('Extract the invoice total.\n'.repeat(1000));
  const bounds = await field.boundingBox();
  expect(bounds?.width).toBeGreaterThan(1200);
  expect((bounds?.y ?? 0) + (bounds?.height ?? 0)).toBeCloseTo(976, 0);
  await page.getByText('Preview', { exact: true }).click();
  await expect(page.locator('.markdown-field-preview')).toBeVisible();
  expect(await field.boundingBox()).toEqual(bounds);
});

test('Retry stays next to the loading error on a tall screen', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 1000 });
  await page.route('**/api/v1/prompts', (route) => route.fulfill({ status: 503, json: {} }));
  await page.goto('/prompts/editor/?id=p1');
  const retry = page.getByRole('button', { name: 'Retry' });
  await expect(retry).toBeVisible();
  const error = (await page.getByRole('alert').boundingBox())!;
  expect((await retry.boundingBox())!.y - error.y).toBeLessThan(100);
});
