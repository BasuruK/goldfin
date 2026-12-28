import { expect, test, type Locator, type Page, type Route } from '@playwright/test';

interface Refusal {
  status: number;
  message: string;
}

const CREATED_AT = '2026-01-01T00:00:00Z';
const DATASETS = [
  { id: 'd1', name: 'Invoices', createdAt: CREATED_AT, documentCount: 0 },
  { id: 'd2', name: 'Receipts', createdAt: CREATED_AT, documentCount: 0 }
];

/** The file name in an upload, after checking it is one Document in the "document" field. */
function uploadedName(route: Route): string {
  const body = route.request().postDataBuffer()?.toString() ?? '';
  const parts = [
    ...body.matchAll(/name="([^"]*)"; filename="([^"]*)"\r\n[^\r]*\r\n\r\n([\s\S]*?)\r\n--/g)
  ];
  expect(parts).toHaveLength(1);
  const [, field, name = '', contents] = parts[0] ?? [];
  expect(field).toBe('document');
  expect(contents).toBe(`contents of ${name}`);
  return name;
}

function documentNamed(name: string, id: string) {
  return { id, name, mediaType: 'application/pdf', size: 2048, uploadedAt: CREATED_AT };
}

/**
 * Serves Datasets d1 and d2 and stores what is uploaded. `answer` runs before each upload is
 * answered: it may hold it, and a returned Refusal refuses it.
 */
async function mockUploadApi(
  page: Page,
  answer: (name: string, route: Route) => Promise<Refusal | undefined> = async () => undefined
) {
  const api = {
    /** `<Dataset id> <file name>` for every upload request. */
    uploads: [] as string[],
    saved: { d1: [], d2: [] } as Record<string, ReturnType<typeof documentNamed>[]>,
    maxInFlight: 0
  };
  let inFlight = 0;
  await page.route('**/api/v1/datasets', (route) =>
    route.fulfill({ json: { datasets: DATASETS } })
  );
  await page.route('**/api/v1/datasets/*', (route) => {
    const id = new URL(route.request().url()).pathname.split('/').at(-1);
    const dataset = DATASETS.find((candidate) => candidate.id === id);
    return route.fulfill({ json: { ...dataset, documents: api.saved[id ?? ''] } });
  });
  await page.route('**/api/v1/datasets/*/documents', async (route) => {
    expect(route.request().method()).toBe('POST');
    const id = new URL(route.request().url()).pathname.split('/').at(-2) ?? '';
    const name = uploadedName(route);
    // Taken now: uploads answered together must not share an id.
    const documentId = `id-${api.uploads.push(`${id} ${name}`)}`;
    api.maxInFlight = Math.max(api.maxInFlight, ++inFlight);
    const refusal = await answer(name, route);
    inFlight -= 1;
    if (refusal) {
      return route.fulfill({ status: refusal.status, json: { message: refusal.message } });
    }
    const document = documentNamed(name, documentId);
    api.saved[id]?.push(document);
    return route.fulfill({ status: 201, json: document });
  });
  return api;
}

const files = (...names: string[]) =>
  names.map((name) => ({
    name,
    mimeType: 'application/octet-stream',
    buffer: Buffer.from(`contents of ${name}`)
  }));

const fileInput = (page: Page) => page.getByLabel('Upload Documents');
const uploadRows = (page: Page) =>
  page.getByRole('list', { name: 'Uploads' }).getByRole('listitem');
const summary = (page: Page) =>
  page.getByRole('status').filter({ hasText: /saved|refused|failed|Uploading/ });

async function openInvoices(page: Page) {
  await page.goto('/evaluations/test-data/?dataset=d1');
  await expect(page.getByText('This Dataset has no Documents yet.')).toBeVisible();
}

test('of 50 chosen files 47 are saved and the 3 refused are listed first, with why', async ({
  page
}) => {
  const refusals: Partial<Record<string, Refusal>> = {
    'file-07.pdf': { status: 413, message: 'The Document is over 30 MB.' },
    'file-23.exe': { status: 400, message: 'Unsupported Document type.' },
    'file-41.pdf': { status: 409, message: 'The Dataset already holds 200 Documents.' }
  };
  const api = await mockUploadApi(page, async (name) => {
    await new Promise((resolve) => setTimeout(resolve, 5));
    return refusals[name];
  });
  const names = Array.from({ length: 50 }, (_, index) => {
    const number = String(index + 1).padStart(2, '0');
    return `file-${number}.${number === '23' ? 'exe' : 'pdf'}`;
  });
  await openInvoices(page);
  // The server decides which types are accepted.
  await expect(fileInput(page)).not.toHaveAttribute('accept');
  await fileInput(page).setInputFiles(files(...names));

  await expect(summary(page)).toHaveText('47 saved, 3 refused.');
  await expect(uploadRows(page)).toHaveCount(50);
  await expect(uploadRows(page).nth(0)).toContainText(
    /file-07\.pdf.*Refused.*The Document is over 30 MB\./
  );
  await expect(uploadRows(page).nth(1)).toContainText(/file-23\.exe.*Unsupported Document type\./);
  await expect(uploadRows(page).nth(2)).toContainText(
    /file-41\.pdf.*already holds 200 Documents\./
  );
  await expect(uploadRows(page).nth(3)).toContainText(/file-01\.pdf.*Saved/);
  await expect(page.getByRole('rowheader')).toHaveCount(47);
  // Uploads in flight together can arrive in any order.
  expect(api.uploads.toSorted()).toEqual(names.map((name) => `d1 ${name}`));
  expect(api.maxInFlight).toBe(3);
});

/** Fires a drag event carrying files; true when the page stopped the browser's own handling. */
function dragFiles(target: Locator, type: 'dragover' | 'drop', ...names: string[]) {
  return target.evaluate(
    (element, event) => {
      const dataTransfer = new DataTransfer();
      for (const name of event.names) {
        dataTransfer.items.add(new File([`contents of ${name}`], name));
      }
      const init = { dataTransfer, bubbles: true, cancelable: true };
      return !element.dispatchEvent(new DragEvent(event.type, init));
    },
    { type, names }
  );
}

/** Holds every upload until `release` is called. */
function gate() {
  const opened = Promise.withResolvers<void>();
  return {
    release: () => opened.resolve(),
    hold: async () => {
      await opened.promise;
      return undefined;
    }
  };
}

test('dropped files upload, more join while they do, and a drop beside the zone does nothing', async ({
  page
}) => {
  const replies = gate();
  const api = await mockUploadApi(page, replies.hold);
  await openInvoices(page);
  const zone = page.getByText('Choose Documents or drop them here');
  expect(await dragFiles(zone, 'dragover', 'a')).toBe(true);
  await dragFiles(zone, 'drop', 'a', 'b', 'c', 'd');
  await dragFiles(zone, 'drop', 'e');
  await expect(uploadRows(page)).toContainText([
    /a.*Uploading/,
    /b.*Uploading/,
    /c.*Uploading/,
    /d.*Waiting/,
    /e.*Waiting/
  ]);
  await expect(summary(page)).toHaveText('Uploading Documents…');
  await expect(page.getByText('0 of 5 finished.')).toBeVisible();

  // Left to the browser, this would open the file in place of the app.
  const heading = page.getByRole('heading', { name: 'Test Data' });
  expect(await dragFiles(heading, 'dragover', 'stray')).toBe(true);
  expect(await dragFiles(heading, 'drop', 'stray')).toBe(true);

  replies.release();
  await expect(summary(page)).toHaveText('5 saved.');
  await expect(page.getByText('finished.')).toBeHidden();
  expect(api.uploads.toSorted()).toEqual(['a', 'b', 'c', 'd', 'e'].map((name) => `d1 ${name}`));
});

test('Retry sends only the refused file again, by keyboard, and keeps focus on its row', async ({
  page
}) => {
  let refuse = true;
  const api = await mockUploadApi(page, async (name) =>
    name === 'b' && refuse ? { status: 400, message: 'The Document is empty.' } : undefined
  );
  // Asked before the page loads: on a busy machine a key press can overtake a late request.
  const chooser = page.waitForEvent('filechooser');
  await openInvoices(page);
  await fileInput(page).focus();
  await page.keyboard.press('Enter');
  await (await chooser).setFiles(files('a', 'b', 'c'));
  await expect(summary(page)).toHaveText('2 saved, 1 refused.');

  refuse = false;
  await page.getByRole('button', { name: 'Retry b' }).focus();
  await page.keyboard.press('Enter');
  await expect(summary(page)).toHaveText('3 saved.');
  await expect(uploadRows(page).first()).toContainText(/b.*Saved/);
  await expect(uploadRows(page).first()).toBeFocused();
  expect(api.uploads.toSorted()).toEqual(['d1 a', 'd1 b', 'd1 b', 'd1 c']);
});

test('a double click on Retry uploads once, even if the refusal returns between the clicks', async ({
  page
}) => {
  const api = await mockUploadApi(page, async () => ({ status: 400, message: 'Empty.' }));
  await openInvoices(page);
  await fileInput(page).setInputFiles(files('a'));
  await expect(summary(page)).toHaveText('1 refused.');
  // Each press is held, so the new refusal is back before the second click.
  await page.getByRole('button', { name: 'Retry a' }).dblclick({ delay: 200 });
  await expect(summary(page)).toHaveText('1 refused.');
  expect(api.uploads).toEqual(['d1 a', 'd1 a']);
});

test('a lost reply says the Document may be saved, and reads the list again to show it', async ({
  page
}) => {
  const api = await mockUploadApi(page);
  await page.route('**/api/v1/datasets/d1/documents', (route) => {
    api.saved.d1?.push(documentNamed(uploadedName(route), 'kept'));
    return route.abort();
  });
  await openInvoices(page);
  await fileInput(page).setInputFiles(files('a.pdf'));
  await expect(uploadRows(page)).toContainText([
    /a\.pdf.*Failed.*Could not reach the API.*may still have been saved.*can add a second copy\./
  ]);
  await expect(page.getByRole('rowheader')).toContainText(['a.pdf']);
  await page.getByRole('link', { name: 'All Datasets' }).click();
  await expect(page.getByRole('row', { name: 'Invoices 1' })).toBeVisible();
});

test('leaving during an upload asks first, and leaving anyway sends nothing still waiting', async ({
  page
}) => {
  const replies = gate();
  const api = await mockUploadApi(page, replies.hold);
  const asked: string[] = [];
  let leave = false;
  page.on('dialog', (dialog) => {
    asked.push(dialog.type());
    void (leave ? dialog.accept() : dialog.dismiss());
  });
  await page.goto('/evaluations/test-data/');
  const allDatasets = page.getByRole('link', { name: 'All Datasets' });
  await page.getByRole('link', { name: 'Receipts' }).click();
  await allDatasets.click();
  await page.getByRole('link', { name: 'Invoices' }).click();
  await fileInput(page).setInputFiles(files('a', 'b', 'c', 'd', 'e'));
  await expect(uploadRows(page)).toHaveCount(5);
  const stays = async (dialogs: string[]) => {
    await expect.poll(() => asked).toEqual(dialogs);
    await expect(page).toHaveURL(/dataset=d1$/);
    await expect(uploadRows(page)).toHaveCount(5);
  };

  await allDatasets.click();
  await stays(['confirm']);
  await page.evaluate(() => history.back());
  await stays(['confirm', 'confirm']);
  await page.evaluate(() => location.reload());
  await stays(['confirm', 'confirm', 'beforeunload']);

  // From the history menu, straight from one Dataset to another.
  leave = true;
  await page.evaluate(() => history.go(-2));
  await expect(page).toHaveURL(/dataset=d2$/);
  await expect(page.getByText('This Dataset has no Documents yet.')).toBeVisible();
  await expect(uploadRows(page)).toHaveCount(0);

  replies.release();
  // The three in flight finish and count for the Dataset they were chosen for.
  await allDatasets.click();
  await expect(page.getByRole('row', { name: 'Invoices 3' })).toBeVisible();
  await expect(page.getByRole('row', { name: 'Receipts 0' })).toBeVisible();
  expect(api.uploads.toSorted()).toEqual(['d1 a', 'd1 b', 'd1 c']);
  // With nothing uploading, leaving asks nothing.
  expect(asked).toEqual(['confirm', 'confirm', 'beforeunload', 'confirm']);
});

for (const width of [375, 1280]) {
  test(`at ${width}px, 50 uploads with long names stay inside the page`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    await mockUploadApi(page, async (name) =>
      name.startsWith('0') ? { status: 400, message: 'W'.repeat(120) } : undefined
    );
    const names = Array.from({ length: 50 }, (_, index) => `${index}`.padEnd(150, 'W'));
    await openInvoices(page);
    await fileInput(page).setInputFiles(files(...names));
    await expect(summary(page)).toHaveText('49 saved, 1 refused.');
    const list = page.getByRole('list', { name: 'Uploads' });
    for (const box of [page.locator('.content'), list, uploadRows(page).first()]) {
      expect(await box.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
    }
    // The list scrolls, so 50 rows do not push the Documents out of reach.
    expect((await list.boundingBox())?.height).toBeLessThan(400);
  });
}

const deleteTrigger = (page: Page) => page.getByRole('button', { name: 'Delete', exact: true });

test('the Dataset cannot be deleted until its uploads finish', async ({ page }) => {
  const replies = gate();
  await mockUploadApi(page, replies.hold);
  await openInvoices(page);
  const why = page.getByText('Delete is available once the uploads finish.');
  // The name comes before the upload control, so it is clear what is being uploaded into.
  const top = async (locator: Locator) => (await locator.boundingBox())?.y ?? 0;
  const name = page.getByRole('heading', { name: 'Invoices' });
  expect(await top(name)).toBeLessThan(
    await top(page.getByText('Choose Documents or drop them here'))
  );

  await fileInput(page).setInputFiles(files('a'));
  await expect(deleteTrigger(page)).toBeDisabled();
  await expect(deleteTrigger(page)).toHaveAccessibleDescription(
    'Delete is available once the uploads finish.'
  );
  await expect(why).toBeVisible();
  replies.release();
  await expect(deleteTrigger(page)).toBeEnabled();
  await expect(why).toBeHidden();
});

test('leaving an upload behind does not keep the next Dataset from being deleted', async ({
  page
}) => {
  const replies = gate();
  await mockUploadApi(page, replies.hold);
  page.on('dialog', (dialog) => void dialog.accept());
  await page.goto('/evaluations/test-data/');
  await page.getByRole('link', { name: 'Receipts' }).click();
  await page.getByRole('link', { name: 'All Datasets' }).click();
  await page.getByRole('link', { name: 'Invoices' }).click();
  await fileInput(page).setInputFiles(files('a'));
  await expect(deleteTrigger(page)).toBeDisabled();
  // From the history menu, straight from one Dataset to another.
  await page.evaluate(() => history.go(-2));
  await expect(page.getByRole('heading', { name: 'Receipts' })).toBeVisible();
  await expect(deleteTrigger(page)).toBeEnabled();
});

test('coming back to a Dataset still being uploaded to keeps Delete waiting', async ({ page }) => {
  const replies = gate();
  await mockUploadApi(page, replies.hold);
  page.on('dialog', (dialog) => void dialog.accept());
  await openInvoices(page);
  await fileInput(page).setInputFiles(files('a'));
  await page.getByRole('link', { name: 'All Datasets' }).click();
  await page.getByRole('link', { name: 'Invoices' }).click();
  await expect(page.getByText('This Dataset has no Documents yet.')).toBeVisible();
  await expect(deleteTrigger(page)).toBeDisabled();
  replies.release();
  await deleteTrigger(page).click();
  await expect(page.getByRole('alertdialog')).toContainText('This erases 1 Document in');
});

/** Removes "old.pdf" from d1, answering only after `meanwhile` has run. */
async function removeOld(page: Page, api: { saved: Record<string, { id: string }[]> }) {
  const reply = Promise.withResolvers<void>();
  await page.route('**/api/v1/datasets/d1/documents/old', async (route) => {
    api.saved.d1 = api.saved.d1?.filter(({ id }) => id !== 'old') ?? [];
    await reply.promise;
    return route.fulfill({ status: 204 });
  });
  await page.getByRole('button', { name: 'Remove old.pdf' }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Remove' }).click();
  return () => reply.resolve();
}

test('a removal keeps the Documents uploaded while it was waiting', async ({ page }) => {
  const replies = gate();
  const api = await mockUploadApi(page, replies.hold);
  api.saved.d1 = [documentNamed('old.pdf', 'old')];
  await page.goto('/evaluations/test-data/?dataset=d1');
  await fileInput(page).setInputFiles(files('new.pdf'));
  const answer = await removeOld(page, api);
  replies.release();
  await expect(page.getByRole('rowheader', { includeHidden: true })).toHaveCount(2);
  answer();
  await expect(page.getByRole('rowheader')).toContainText(['new.pdf']);
  await expect(page.getByRole('rowheader')).toHaveCount(1);
});

test('a refresh read before a removal cannot bring the Document back', async ({ page }) => {
  const api = await mockUploadApi(page);
  api.saved.d1 = [documentNamed('old.pdf', 'old')];
  await page.route('**/api/v1/datasets/d1/documents', (route) => route.abort());
  const refresh = Promise.withResolvers<void>();
  let reads = 0;
  await page.route('**/api/v1/datasets/d1', async (route) => {
    if (++reads === 1) return route.fallback();
    const stale = { ...DATASETS[0], documents: api.saved.d1 };
    await refresh.promise;
    return route.fulfill({ json: stale });
  });
  await page.goto('/evaluations/test-data/?dataset=d1');
  // The lost upload reply starts a read of the Dataset.
  await fileInput(page).setInputFiles(files('new.pdf'));
  await expect(uploadRows(page)).toContainText([/Failed/]);
  const answer = await removeOld(page, api);
  answer();
  await expect(page.getByText('This Dataset has no Documents yet.')).toBeVisible();
  const late = page.waitForEvent('requestfinished');
  refresh.resolve();
  await late;
  await expect(page.getByText('This Dataset has no Documents yet.')).toBeVisible();
  await expect(page.getByRole('rowheader')).toHaveCount(0);
});

/**
 * d1 where the reply to "lost.pdf" never arrives though it is saved, the reply to "slow.pdf" waits
 * for `release`, and the read that follows the lost reply is taken then and answered on `reread`.
 */
async function mockLostReply(page: Page) {
  const api = await mockUploadApi(page);
  const slow = Promise.withResolvers<void>();
  const reread = Promise.withResolvers<void>();
  await page.route('**/api/v1/datasets/d1/documents', async (route) => {
    const name = uploadedName(route);
    const document = documentNamed(name, `id-${name}`);
    if (name === 'lost.pdf') {
      api.saved.d1?.push(document);
      return route.abort();
    }
    await slow.promise;
    return route.fulfill({ status: 201, json: document });
  });
  let reads = 0;
  await page.route('**/api/v1/datasets/d1', async (route) => {
    if (++reads !== 2) return route.fallback();
    const taken = { ...DATASETS[0], documents: [...(api.saved.d1 ?? [])] };
    await reread.promise;
    return route.fulfill({ json: taken });
  });
  return { api, release: () => slow.resolve(), reread: () => reread.resolve() };
}

test('an upload that finishes first does not discard the read after a lost reply', async ({
  page
}) => {
  const mock = await mockLostReply(page);
  await openInvoices(page);
  await fileInput(page).setInputFiles(files('slow.pdf', 'lost.pdf'));
  await expect(uploadRows(page)).toContainText([/lost\.pdf.*Failed/, /slow\.pdf.*Uploading/]);
  mock.api.saved.d1?.push(documentNamed('slow.pdf', 'id-slow.pdf'));
  mock.release();
  await expect(page.getByRole('rowheader')).toContainText(['slow.pdf']);
  mock.reread();
  await expect(page.getByRole('rowheader')).toContainText(['lost.pdf', 'slow.pdf']);
  await page.getByRole('link', { name: 'All Datasets' }).click();
  await expect(page.getByRole('row', { name: 'Invoices 2' })).toBeVisible();
});

test('a Document already counted by a read is not counted again', async ({ page }) => {
  const mock = await mockLostReply(page);
  // Saved before the read, though its reply comes after it.
  mock.api.saved.d1?.push(documentNamed('slow.pdf', 'id-slow.pdf'));
  mock.reread();
  await page.goto('/evaluations/test-data/?dataset=d1');
  await expect(page.getByRole('rowheader')).toContainText(['slow.pdf']);
  await fileInput(page).setInputFiles(files('slow.pdf', 'lost.pdf'));
  await expect(page.getByRole('rowheader')).toContainText(['slow.pdf', 'lost.pdf']);
  mock.release();
  await expect(summary(page)).toHaveText('1 saved, 1 failed.');
  await page.getByRole('link', { name: 'All Datasets' }).click();
  await expect(page.getByRole('row', { name: 'Invoices 2' })).toBeVisible();
});
