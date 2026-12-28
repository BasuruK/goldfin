import { expect, test, type Page } from '@playwright/test';

interface Dataset {
  id: string;
  name: string;
  createdAt: string;
  documentCount: number;
}

const CREATED_AT = '2026-01-01T00:00:00Z';
const DOCX = 'application/vnd.openxmlformats-officedocument.wordprocessingml.document';

// Upload times are shown in local time.
test.use({ timezoneId: 'UTC' });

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

function documentNamed(
  name: string,
  { id = `id of ${name}`, mediaType = 'application/pdf', size = 2048, at = '05:07' } = {}
) {
  return { id, name, mediaType, size, uploadedAt: `2026-01-02T09:${at}.123456Z` };
}

/** Serves each Dataset with its Documents; returns every request made for one. */
async function mockDocumentApi(
  page: Page,
  documents: Partial<Record<string, ReturnType<typeof documentNamed>[]>>,
  datasets = [invoices, receipts]
) {
  const requests: string[] = [];
  await page.route('**/api/v1/datasets/*', (route) => {
    const { pathname } = new URL(route.request().url());
    requests.push(`${route.request().method()} ${pathname}`);
    const dataset = datasets.find(({ id }) => pathname.endsWith(`/${id}`));
    if (!dataset) return route.fulfill({ status: 404, json: { message: 'Dataset not found.' } });
    return route.fulfill({ json: { ...dataset, documents: documents[dataset.id] ?? [] } });
  });
  return requests;
}

test('selecting a Dataset shows each Document, and tells a repeated name apart', async ({
  page
}) => {
  await mockDatasetApi(page, [invoices, receipts]);
  const twin = { size: 512, at: '05:07' };
  const requests = await mockDocumentApi(page, {
    d1: [
      documentNamed('invoice.pdf', { ...twin, id: '3f2a9c1e-7b44-4d0a-9a53-0c6f5a1e2b10' }),
      documentNamed('invoice.pdf', { ...twin, id: 'b81d04f7-12cc-4f3e-8f0e-9d2a7c4b6e91' }),
      documentNamed('scan.jpg', { mediaType: 'image/jpeg', size: 1500 }),
      documentNamed('stamp.png', { mediaType: 'image/png', size: 999_999 }),
      documentNamed('contract.docx', { mediaType: DOCX, size: 30_000_000 }),
      documentNamed('notes.txt', { mediaType: 'text/plain', size: 1 })
    ]
  });
  await page.goto('/evaluations/test-data/');
  await page.getByRole('link', { name: 'Invoices' }).click();
  await expect(page).toHaveURL('/evaluations/test-data/?dataset=d1');
  await expect(page.getByRole('heading', { name: 'Invoices' })).toBeVisible();
  const rows = page.getByRole('table', { name: 'Documents in Invoices' }).locator('tbody tr');
  const column = (label: string) => rows.locator(`[data-label="${label}"]`);
  await expect(column('Name')).toContainText([
    'invoice.pdf ID 3f2a9c1e',
    'invoice.pdf ID b81d04f7',
    'scan.jpg',
    'stamp.png',
    'contract.docx',
    'notes.txt'
  ]);
  await expect(column('Type')).toHaveText(['PDF', 'PDF', 'JPEG', 'PNG', 'DOCX', 'Plain text']);
  const sizes = ['512 B', '512 B', '1.5 KB', '1.0 MB', '30.0 MB', '1 B'];
  await expect(column('Size')).toHaveText(sizes);
  await expect(column('Uploaded').first()).toHaveText('Jan 2, 2026, 9:05:07 AM');
  expect(requests).toEqual(['GET /api/v1/datasets/d1']);
});

test('a deleted Dataset says so and leaves the list; an empty one says so', async ({ page }) => {
  // The list is read before the Dataset is deleted.
  await mockDatasetApi(page, [invoices, { ...receipts, id: 'gone', name: 'Old scans' }]);
  const requests = await mockDocumentApi(page, {});
  await page.goto('/evaluations/test-data/');
  await page.getByRole('link', { name: 'Old scans' }).click();
  await expect(page.getByRole('heading', { name: 'Dataset unavailable' })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveText('Dataset not found.');
  await expect(page.getByRole('button', { name: 'Retry' })).toBeHidden();
  await page.getByRole('link', { name: 'All Datasets' }).click();
  await expect(page.getByRole('row', { name: 'Invoices 12' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Old scans' })).toBeHidden();

  await page.getByRole('link', { name: 'Invoices' }).click();
  await expect(page.getByText('This Dataset has no Documents yet.')).toBeVisible();
  await expect(page.getByRole('table')).toBeHidden();
  await page.goto('/evaluations/test-data/?dataset=gone');
  await expect(page.getByRole('alert')).toHaveText('Dataset not found.');
  expect(requests).toEqual(['gone', 'd1', 'gone'].map((id) => `GET /api/v1/datasets/${id}`));
});

test('Documents load, then a failure shows the error and Retry loads them', async ({ page }) => {
  await mockDatasetApi(page, [invoices]);
  await mockDocumentApi(page, { d1: [documentNamed('March invoice.pdf')] });
  const reply = Promise.withResolvers<void>();
  let calls = 0;
  await page.route('**/api/v1/datasets/d1', async (route) => {
    calls += 1;
    if (calls > 1) return route.fallback();
    await reply.promise;
    return route.fulfill({ status: 503, json: { message: 'Could not load the Dataset.' } });
  });
  await page.goto('/evaluations/test-data/?dataset=d1');
  await expect(page.getByRole('status').filter({ hasText: 'Loading Documents…' })).toBeVisible();
  reply.resolve();
  await expect(page.getByRole('alert')).toHaveText('Goldfin is unavailable right now. Try again.');
  await page.getByRole('button', { name: 'Retry' }).click();
  await expect(page.getByRole('rowheader')).toContainText(['March invoice.pdf']);
  await expect(page.getByRole('alert')).toBeHidden();
});

for (const outcome of ['reply', 'failure']) {
  test(`a slow ${outcome} for a previous Dataset does not replace the current one`, async ({
    page
  }) => {
    await mockDatasetApi(page, [invoices, receipts]);
    await mockDocumentApi(page, {
      d1: [documentNamed('March invoice.pdf')],
      d2: [documentNamed('taxi receipt.pdf')]
    });
    const reply = Promise.withResolvers<void>();
    await page.route('**/api/v1/datasets/d1', async (route) => {
      await reply.promise;
      if (outcome === 'failure') return route.fulfill({ status: 503, json: {} });
      return route.fallback();
    });
    await page.goto('/evaluations/test-data/');
    await page.getByRole('link', { name: 'Invoices' }).click();
    await page.getByRole('link', { name: 'All Datasets' }).click();
    await page.getByRole('link', { name: 'Receipts' }).click();
    await expect(page.getByRole('rowheader')).toContainText(['taxi receipt.pdf']);
    const late = page.waitForEvent('requestfinished');
    reply.resolve();
    await late;
    await expect(page.getByRole('heading', { name: 'Receipts' })).toBeVisible();
    await expect(page.getByRole('rowheader')).toContainText(['taxi receipt.pdf']);
  });
}

test('the chosen Dataset survives reload, Back and Forward, by keyboard alone', async ({
  page
}) => {
  await mockDatasetApi(page, [invoices, receipts]);
  await mockDocumentApi(page, {
    d1: [documentNamed('March invoice.pdf')],
    d2: [documentNamed('taxi receipt.pdf')]
  });
  const documentNames = page.getByRole('rowheader');
  await page.goto('/evaluations/test-data/');
  await page.getByRole('link', { name: 'Receipts' }).focus();
  await page.keyboard.press('Enter');
  await expect(documentNames).toContainText(['taxi receipt.pdf']);
  // A create here would add to a list that is not on screen.
  await expect(page.getByRole('button', { name: 'New Dataset' })).toBeHidden();

  await page.reload();
  await expect(documentNames).toContainText(['taxi receipt.pdf']);
  await page.goBack();
  await expect(page.getByRole('row', { name: 'Invoices 12' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'New Dataset' })).toBeVisible();
  await page.goForward();
  await expect(documentNames).toContainText(['taxi receipt.pdf']);

  // The history menu can jump from one Dataset straight to another, past the list between.
  await page.getByRole('link', { name: 'All Datasets' }).click();
  await page.getByRole('link', { name: 'Invoices' }).click();
  await expect(documentNames).toContainText(['March invoice.pdf']);
  await page.evaluate(() => history.go(-2));
  await expect(documentNames).toContainText(['taxi receipt.pdf']);
});

test('sizes and upload times sort by value, not by their labels', async ({ page }) => {
  await mockDatasetApi(page, [invoices]);
  await mockDocumentApi(page, {
    d1: [
      // As labels, "1.0 MB" would sort before "2.0 KB", and "Feb" before "Jan".
      documentNamed('large', { size: 1_000_000, at: '05:09' }),
      documentNamed('small', { size: 2000, at: '05:07' }),
      { ...documentNamed('february', { size: 3000 }), uploadedAt: '2026-02-01T00:00:00Z' }
    ]
  });
  await page.goto('/evaluations/test-data/?dataset=d1');
  const names = page.getByRole('rowheader');
  await page.getByRole('button', { name: 'Sort by Size, ascending order' }).click();
  await expect(names).toContainText(['small', 'february', 'large']);
  await page.getByRole('button', { name: 'Sort by Uploaded, ascending order' }).click();
  await expect(names).toContainText(['small', 'large', 'february']);
});

for (const width of [375, 1280]) {
  test(`at ${width}px, 200 Documents with long unbroken names stay inside the page`, async ({
    page
  }) => {
    await page.setViewportSize({ width, height: 800 });
    const title = 'W'.repeat(80);
    const documents = Array.from({ length: 200 }, (_, index) =>
      documentNamed('W'.repeat(200), { id: `${index}` })
    );
    await mockDocumentApi(page, { d1: documents }, [{ ...invoices, name: title }]);
    await page.goto('/evaluations/test-data/?dataset=d1');
    await expect(page.getByRole('rowheader')).toHaveCount(200);
    // The content column scrolls and the table clips, so each is measured for itself.
    for (const box of [
      page.locator('.content'),
      page.getByRole('heading', { name: title }),
      page.getByRole('table'),
      page.getByRole('rowheader').last()
    ]) {
      expect(await box.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
    }
  });
}

/**
 * Serves d1 with `documents`, applying renames and deletes. `answer` runs before each change is
 * answered: it may hold it, and a returned refusal answers it instead.
 */
async function mockChangeApi(
  page: Page,
  documents: ReturnType<typeof documentNamed>[] = [],
  answer: () => Promise<{ status: number; message: string } | undefined> = async () => undefined
) {
  const api = {
    datasets: [{ ...invoices, documentCount: documents.length }],
    documents: [...documents],
    /** `<method> <path> <body>` of every request for one Dataset or Document. */
    requests: [] as string[]
  };
  await page.route('**/api/v1/datasets', (route) =>
    route.fulfill({ json: { datasets: api.datasets } })
  );
  await page.route('**/api/v1/datasets/**', async (route) => {
    const method = route.request().method();
    const { pathname } = new URL(route.request().url());
    const body = route.request().postData();
    api.requests.push([method, pathname, body].filter(Boolean).join(' '));
    const [dataset] = api.datasets;
    if (method === 'GET') {
      if (dataset) return route.fulfill({ json: { ...dataset, documents: api.documents } });
      return route.fulfill({ status: 404, json: { message: 'Dataset not found.' } });
    }
    const refusal = await answer();
    if (refusal) {
      return route.fulfill({ status: refusal.status, json: { message: refusal.message } });
    }
    if (method === 'PATCH') {
      const { name } = route.request().postDataJSON() as { name: string };
      api.datasets = api.datasets.map((held) => ({ ...held, name: name.trim() }));
      return route.fulfill({ json: api.datasets[0] });
    }
    const documentId = decodeURIComponent(pathname.split('/documents/')[1] ?? '');
    if (documentId) {
      api.documents = api.documents.filter(({ id }) => id !== documentId);
      api.datasets = api.datasets.map((held) => ({ ...held, documentCount: api.documents.length }));
    } else {
      api.datasets = [];
    }
    return route.fulfill({ status: 204 });
  });
  return api;
}

const dialogNamed = (page: Page, name: string) =>
  page.getByRole('alertdialog', { name }).or(page.getByRole('dialog', { name }));

async function openDelete(page: Page) {
  await page.getByRole('button', { name: 'Delete', exact: true }).click();
  return dialogNamed(page, 'Delete this Dataset?');
}

const KEPT = 'Past Runs and saved Probes keep';

test('deleting a Dataset asks first, then returns to the list without it', async ({ page }) => {
  const twelve = Array.from({ length: 12 }, (_, index) => documentNamed(`${index}.pdf`));
  const api = await mockChangeApi(page, twelve);
  await page.goto('/evaluations/test-data/');
  await page.getByRole('link', { name: 'Invoices' }).click();

  const dialog = await openDelete(page);
  await expect(dialog).toContainText('This erases 12 Documents in “Invoices”.');
  await expect(dialog).toContainText(
    `${KEPT} each Document’s name and extracted text until they are deleted or replaced.`
  );
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(dialog).toBeHidden();
  expect(api.requests).toEqual(['GET /api/v1/datasets/d1']);

  await (await openDelete(page)).getByRole('button', { name: 'Delete' }).click();
  await expect(page).toHaveURL('/evaluations/test-data/');
  await expect(page.getByRole('heading', { name: 'No Datasets yet' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Test Data' })).toBeFocused();
  expect(api.requests).toEqual(['GET /api/v1/datasets/d1', 'DELETE /api/v1/datasets/d1']);
  // The history entry was replaced, so Back does not return to the deleted Dataset.
  await page.goBack();
  await expect(page).toHaveURL('/evaluations/test-data/');
});

for (const [count, says] of [
  [0, '“Invoices” has no Documents, so none will be erased.'],
  [1, 'This erases 1 Document in “Invoices”.']
] as const) {
  test(`the delete dialog for a Dataset of ${count} says what will be erased`, async ({ page }) => {
    await mockChangeApi(page, [documentNamed('a.pdf')].slice(0, count));
    await page.goto('/evaluations/test-data/?dataset=d1');
    await expect(await openDelete(page)).toContainText(says);
  });
}

test('a refused delete shows the server reason, and can be tried again', async ({ page }) => {
  const reason = 'A Workflow uses this Dataset.';
  let calls = 0;
  const api = await mockChangeApi(page, [], async () =>
    ++calls === 1 ? { status: 409, message: reason } : undefined
  );
  await page.goto('/evaluations/test-data/?dataset=d1');
  const dialog = await openDelete(page);
  await dialog.getByRole('button', { name: 'Delete' }).click();
  await expect(dialog.getByRole('alert')).toHaveText(reason);
  // A refusal may mean it is already gone, so the Dataset is read to tell.
  expect(api.requests.at(-1)).toBe('GET /api/v1/datasets/d1');
  await dialog.getByRole('button', { name: 'Delete' }).click();
  await expect(page.getByRole('heading', { name: 'No Datasets yet' })).toBeVisible();
});

test('a failed delete says Documents may be gone, and reads the Dataset again', async ({
  page
}) => {
  const api = await mockChangeApi(page, [documentNamed('a.pdf')], async () => ({
    status: 503,
    message: 'Could not delete the Dataset.'
  }));
  await page.goto('/evaluations/test-data/?dataset=d1');
  const dialog = await openDelete(page);
  await dialog.getByRole('button', { name: 'Delete' }).click();
  await expect(dialog.getByRole('alert')).toHaveText(
    'Goldfin is unavailable right now. Try again. Some Documents may already be erased, even if still listed. Delete again to finish.'
  );
  // One read finds the Dataset is still there, and one brings the page up to date.
  const read = 'GET /api/v1/datasets/d1';
  await expect.poll(() => api.requests).toEqual([read, 'DELETE /api/v1/datasets/d1', read, read]);
});

for (const [reply, status, message] of [
  ['lost', 503, 'Could not delete the Dataset.'],
  ['404', 404, 'Dataset not found.']
] as const) {
  test(`a ${reply} reply for a Dataset that is gone returns to the list`, async ({ page }) => {
    const api = await mockChangeApi(page, [], async () => {
      api.datasets = [];
      return { status, message };
    });
    await page.goto('/evaluations/test-data/?dataset=d1');
    await (await openDelete(page)).getByRole('button', { name: 'Delete' }).click();
    await expect(page).toHaveURL('/evaluations/test-data/');
    await expect(page.getByRole('heading', { name: 'No Datasets yet' })).toBeVisible();
  });
}

test('a Dataset that a newer list already holds is listed once', async ({ page }) => {
  await mockDatasetApi(page, [invoices]);
  const reply = Promise.withResolvers<void>();
  const saved: Dataset[] = [];
  await page.route('**/api/v1/datasets', async (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ json: { datasets: [invoices, ...saved] } });
    }
    saved.push({ id: 'd3', name: 'Contracts', createdAt: CREATED_AT, documentCount: 0 });
    await reply.promise;
    return route.fulfill({ status: 201, json: saved[0] });
  });
  await page.goto('/evaluations/test-data/');
  const dialog = await openNewDataset(page);
  await dialog.getByLabel('Dataset name').fill('Contracts');
  await dialog.getByRole('button', { name: 'Create' }).click();
  await page.keyboard.press('Escape');
  const nav = page.getByRole('navigation', { name: 'Primary' });
  await nav.getByRole('link', { name: 'Home' }).click();
  await nav.getByRole('link', { name: 'Test Data' }).click();
  await expect(page.getByRole('row', { name: 'Contracts 0' })).toBeVisible();
  const late = page.waitForEvent('requestfinished');
  reply.resolve();
  await late;
  await expect(page.getByRole('row', { name: 'Contracts 0' })).toHaveCount(1);
  await expect(page.getByRole('row', { name: 'Invoices 12' })).toBeVisible();
});

const removeButton = (page: Page, name: string) =>
  page.getByRole('button', { name: `Remove ${name}, ID` });

async function confirmRemoval(page: Page, name: string) {
  await removeButton(page, name).click();
  const dialog = dialogNamed(page, 'Remove this Document?');
  await dialog.getByRole('button', { name: 'Remove' }).click();
  return dialog;
}

test('removing a Document asks first, then drops it and keeps focus in the list', async ({
  page
}) => {
  const api = await mockChangeApi(page, [documentNamed('a.pdf'), documentNamed('b.pdf')]);
  await page.goto('/evaluations/test-data/?dataset=d1');
  await removeButton(page, 'a.pdf').click();
  const dialog = dialogNamed(page, 'Remove this Document?');
  await expect(dialog).toContainText(
    `This erases “a.pdf” (ID id of a.) from “Invoices”. ${KEPT} its name and extracted text until they are deleted or replaced.`
  );
  expect(api.requests).toEqual(['GET /api/v1/datasets/d1']);

  await dialog.getByRole('button', { name: 'Remove' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('rowheader')).toContainText(['b.pdf']);
  await expect(page.getByRole('rowheader')).toHaveCount(1);
  await expect(removeButton(page, 'b.pdf')).toBeFocused();
  expect(api.requests).toEqual([
    'GET /api/v1/datasets/d1',
    'DELETE /api/v1/datasets/d1/documents/id%20of%20a.pdf'
  ]);

  await confirmRemoval(page, 'b.pdf');
  await expect(page.getByText('This Dataset has no Documents yet.')).toBeFocused();
  await page.getByRole('link', { name: 'All Datasets' }).click();
  await expect(page.getByRole('row', { name: 'Invoices 0' })).toBeVisible();
});

test('a refused removal shows the server reason and keeps the Document', async ({ page }) => {
  await mockChangeApi(page, [documentNamed('a.pdf')], async () => ({
    status: 409,
    message: 'A Run is using this Document.'
  }));
  await page.goto('/evaluations/test-data/?dataset=d1');
  const dialog = await confirmRemoval(page, 'a.pdf');
  await expect(dialog.getByRole('alert')).toHaveText('A Run is using this Document.');
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(removeButton(page, 'a.pdf')).toBeFocused();
});

test('a failed removal says the Document may be gone', async ({ page }) => {
  const api = await mockChangeApi(page, [documentNamed('a.pdf')], async () => ({
    status: 503,
    message: 'Could not delete the Document.'
  }));
  await page.goto('/evaluations/test-data/?dataset=d1');
  const dialog = await confirmRemoval(page, 'a.pdf');
  await expect(dialog.getByRole('alert')).toHaveText(
    'Goldfin is unavailable right now. Try again. It may already be erased, even if still listed. Remove it again to finish.'
  );
  expect(api.requests.slice(1)).toEqual([
    'DELETE /api/v1/datasets/d1/documents/id%20of%20a.pdf',
    'GET /api/v1/datasets/d1'
  ]);
});

test('a lost reply to a removal that happened drops the Document', async ({ page }) => {
  const api = await mockChangeApi(
    page,
    [documentNamed('a.pdf'), documentNamed('b.pdf')],
    async () => {
      api.documents = api.documents.slice(1);
      return { status: 503, message: 'Could not delete the Document.' };
    }
  );
  await page.goto('/evaluations/test-data/?dataset=d1');
  await confirmRemoval(page, 'a.pdf');
  await expect(page.getByRole('rowheader')).toHaveCount(1);
  await expect(removeButton(page, 'b.pdf')).toBeFocused();
});

test('removing a Document that is already gone takes it off the list', async ({ page }) => {
  const api = await mockChangeApi(page, [documentNamed('a.pdf')], async () => {
    api.documents = [];
    return { status: 404, message: 'Document not found.' };
  });
  await page.goto('/evaluations/test-data/?dataset=d1');
  await confirmRemoval(page, 'a.pdf');
  await expect(page.getByText('This Dataset has no Documents yet.')).toBeVisible();
});

async function openRename(page: Page) {
  await page.getByRole('button', { name: 'Rename' }).click();
  return dialogNamed(page, 'Rename Dataset');
}

test('renaming a Dataset sends the typed name and shows the saved one', async ({ page }) => {
  const refused = 'Enter a Dataset name of 1 to 80 characters.';
  let calls = 0;
  const api = await mockChangeApi(page, [documentNamed('a.pdf')], async () =>
    ++calls === 1 ? { status: 400, message: refused } : undefined
  );
  await page.goto('/evaluations/test-data/?dataset=d1');
  const dialog = await openRename(page);
  const name = dialog.getByLabel('Dataset name');
  await expect(name).toBeFocused();
  await expect(name).toHaveValue('Invoices');
  await name.fill('  Bills  ');
  await name.press('Enter');
  await expect(dialog.getByRole('alert')).toHaveText(refused);
  await expect(name).toHaveValue('  Bills  ');

  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('heading', { name: 'Bills' })).toBeVisible();
  await expect(page.getByRole('table', { name: 'Documents in Bills' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Rename' })).toBeFocused();
  await page.getByRole('link', { name: 'All Datasets' }).click();
  await expect(page.getByRole('row', { name: 'Bills 1' })).toBeVisible();
  const sent = 'PATCH /api/v1/datasets/d1 {"name":"  Bills  "}';
  expect(api.requests.filter((request) => request.startsWith('PATCH'))).toEqual([sent, sent]);
});

/** Holds every change until `release` is called. */
function heldChange() {
  const opened = Promise.withResolvers<void>();
  return {
    release: () => opened.resolve(),
    answer: async () => {
      await opened.promise;
      return undefined;
    }
  };
}

test('a late reply to an earlier rename does not replace a later name', async ({ page }) => {
  const api = await mockChangeApi(page);
  const late = Promise.withResolvers<void>();
  let renames = 0;
  await page.route('**/api/v1/datasets/d1', async (route) => {
    if (route.request().method() !== 'PATCH') return route.fallback();
    const { name } = route.request().postDataJSON() as { name: string };
    // Saved on arrival, as the server would; only the first reply is slow to come back.
    api.datasets = api.datasets.map((held) => ({ ...held, name }));
    const [saved] = api.datasets;
    if (++renames === 1) await late.promise;
    return route.fulfill({ json: saved });
  });
  await page.goto('/evaluations/test-data/?dataset=d1');
  let dialog = await openRename(page);
  await dialog.getByLabel('Dataset name').fill('Bills');
  await dialog.getByRole('button', { name: 'Save' }).click();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  dialog = await openRename(page);
  await dialog.getByLabel('Dataset name').fill('Receipts');
  await dialog.getByRole('button', { name: 'Save' }).click();
  // A later round trip, so a second rename sent at once has been answered by now.
  await page.evaluate(() => fetch('/api/v1/datasets'));
  late.resolve();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('heading', { name: 'Receipts' })).toBeVisible();
  await page.getByRole('link', { name: 'All Datasets' }).click();
  await expect(page.getByRole('row', { name: 'Receipts' })).toBeVisible();
});

test('a delete that answers after the operator left does not move them', async ({ page }) => {
  const held = heldChange();
  await mockChangeApi(page, [], held.answer);
  await page.goto('/evaluations/test-data/');
  await page.getByRole('link', { name: 'Invoices' }).click();
  await (await openDelete(page)).getByRole('button', { name: 'Delete' }).click();
  // The modal dialog covers the page, so the operator leaves by the browser's own history.
  await page.goBack();
  const nav = page.getByRole('navigation', { name: 'Primary' });
  await nav.getByRole('link', { name: 'Home' }).click();
  await expect(page).toHaveURL('/');
  const late = page.waitForEvent('requestfinished');
  held.release();
  await late;
  await expect(page).toHaveURL('/');
  await nav.getByRole('link', { name: 'Test Data' }).click();
  await expect(page.getByRole('heading', { name: 'No Datasets yet' })).toBeVisible();
});

for (const [change, row] of [
  ['delete', null],
  ['rename', 'Bills 1'],
  ['removal', 'Invoices 0']
] as const) {
  test(`a list read before a ${change} cannot undo it`, async ({ page }) => {
    const api = await mockChangeApi(page, [documentNamed('a.pdf')]);
    const reply = Promise.withResolvers<void>();
    let reads = 0;
    await page.route('**/api/v1/datasets', async (route) => {
      if (++reads > 1) return route.fallback();
      const stale = { datasets: api.datasets };
      await reply.promise;
      return route.fulfill({ json: stale });
    });
    await page.goto('/evaluations/test-data/?dataset=d1');
    if (change === 'removal') await confirmRemoval(page, 'a.pdf');
    if (change === 'rename') {
      const dialog = await openRename(page);
      await dialog.getByLabel('Dataset name').fill('Bills');
      await dialog.getByRole('button', { name: 'Save' }).click();
      await expect(dialog).toBeHidden();
    }
    if (change === 'delete') {
      await (await openDelete(page)).getByRole('button', { name: 'Delete' }).click();
    } else {
      await page.getByRole('link', { name: 'All Datasets' }).click();
    }
    const late = page.waitForEvent('requestfinished');
    reply.resolve();
    await late;
    const after = row
      ? page.getByRole('row', { name: row })
      : page.getByRole('heading', { name: 'No Datasets yet' });
    await expect(after).toBeVisible();
  });
}
