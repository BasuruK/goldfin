import assert from 'node:assert/strict';
import { expect, test, type Page } from '@playwright/test';
import { boxOf, mockConnectorApi, mockPromptListApi } from './support.ts';

interface SentNode {
  id: string;
  name: string;
  operation?: string;
  connectorId: string;
  inputNodeIds: string[];
  position: { x: number; y: number };
  datasetId?: string;
  failOnRateLimit?: boolean;
}

const CREATED = '2026-01-01T00:00:00Z';
const OCR: SentNode = {
  id: 'n1',
  name: 'OCR',
  connectorId: 'ocr',
  inputNodeIds: [],
  position: { x: 400, y: 0 }
};

const INVOICES = { id: 'ds1', name: 'Invoices', createdAt: CREATED, documentCount: 48 };
const RECEIPTS = { id: 'ds2', name: 'Receipts', createdAt: CREATED, documentCount: 1 };

/** Serves one Node Graph and records the nodes of every save. No Dataset list means it fails to load. */
async function openGraph(
  page: Page,
  nodes: SentNode[] = [OCR],
  datasets: () => (typeof INVOICES)[] | undefined = () => [INVOICES, RECEIPTS]
) {
  const graph = { id: 'g1', name: 'Invoices', nodes, createdAt: CREATED, updatedAt: CREATED };
  const saves: SentNode[][] = [];
  await mockConnectorApi(page, {
    saved: [
      {
        id: 'ocr',
        name: 'Azure OCR',
        providerType: 'azure_document_intelligence',
        baseUrl: 'https://ocr.example.cognitiveservices.azure.com'
      }
    ]
  });
  await mockPromptListApi(page);
  await page.route('**/api/v1/datasets', async (route) => {
    const list = datasets();
    await route.fulfill(list ? { json: { datasets: list } } : { status: 503, json: {} });
  });
  await page.route('**/api/v1/workflows**', async (route) => {
    const request = route.request();
    if (request.method() === 'PUT') {
      assert.equal(new URL(request.url()).pathname, '/api/v1/workflows/g1');
      const body = request.postDataJSON() as { name: string; nodes: SentNode[] };
      assert.equal(body.name, 'Invoices');
      saves.push(body.nodes);
      // The server refuses a node that names a Dataset which does not exist.
      if (body.nodes.some((node) => node.datasetId === 'gone')) {
        await route.fulfill({ status: 400, json: { message: 'Invalid Workflow.' } });
        return;
      }
      graph.nodes = body.nodes;
    }
    const listing = new URL(request.url()).pathname === '/api/v1/workflows';
    await route.fulfill({ json: listing ? { workflows: [graph] } : graph });
  });
  await page.goto('/graphs/editor/?id=g1');
  return saves;
}

const DATASET: SentNode = {
  id: 'd',
  name: 'Dataset',
  operation: 'dataset',
  connectorId: '',
  inputNodeIds: [],
  position: { x: 0, y: 0 }
};
const WIRED: SentNode[] = [DATASET, { ...OCR, inputNodeIds: ['d'] }];
const CHOSEN: SentNode[] = [
  { ...DATASET, datasetId: 'ds1' },
  { ...OCR, inputNodeIds: ['d'] }
];

const addButton = (page: Page) => page.getByRole('button', { name: 'Add node', exact: true });
const card = (page: Page, name: string) =>
  page.getByRole('button', { name: new RegExp(`^${name}, `) });

async function addByKeyboard(page: Page, label: string) {
  await addButton(page).press('Enter');
  const picker = page.getByRole('dialog', { name: 'Add node' });
  // The popover focuses its search on open; typing earlier would be undone by that.
  await expect(picker.getByLabel('Search nodes')).toBeFocused();
  await picker.getByLabel('Search nodes').fill(label);
  await picker.getByLabel('Search nodes').press('Tab');
  const option = picker.getByRole('button', { name: `${label} Built-in` });
  await expect(option).toBeFocused();
  await option.press('Enter');
}

test('adds a Dataset node from the picker, left of the selected node', async ({ page }) => {
  await openGraph(page);
  await addByKeyboard(page, 'Dataset');
  await expect(card(page, 'Dataset')).toHaveAccessibleName('Dataset, Dataset node, output');
  await expect(page.getByText('Not saved: Connect Dataset to OCR.')).toBeVisible();
  expect((await boxOf(card(page, 'Dataset'))).x).toBeLessThan((await boxOf(card(page, 'OCR'))).x);
});

for (const [present, other] of [
  ['Dataset', 'File'],
  ['File', 'Dataset']
] as const) {
  test(`the picker offers no second Document source beside a ${present} node`, async ({ page }) => {
    const source = {
      id: 's',
      name: present,
      operation: present.toLowerCase(),
      connectorId: '',
      inputNodeIds: [],
      position: { x: 0, y: 0 }
    };
    await openGraph(page, [source, OCR]);
    await addButton(page).click();
    const picker = page.getByRole('dialog', { name: 'Add node' });
    const added = picker.getByRole('button', { name: `${present} Built-in · Added`, exact: true });
    await expect(added).toBeDisabled();
    await expect(added).toHaveCSS('opacity', '0.45');
    await expect(
      picker.getByRole('button', { name: `${other} Built-in · ${present} added`, exact: true })
    ).toBeDisabled();
  });
}

const port = (page: Page, name: string) => page.getByRole('button', { name, exact: true });

test('connects a Dataset node to OCR by keyboard and saves both', async ({ page }) => {
  const saves = await openGraph(page);
  await addByKeyboard(page, 'Dataset');
  await card(page, 'Dataset').focus();
  await page.keyboard.press('Shift+Tab');
  await expect(port(page, 'Dataset bottom port')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(
    page.getByText('Connecting from Dataset. Choose a port on another node.')
  ).toBeVisible();
  await port(page, 'OCR top port').press('Space');
  await expect(page.locator('.svelte-flow__edge-path')).toHaveCount(1);
  await expect(page.getByText(/^Connecting from/)).toHaveCount(0);
  await expect.poll(() => saves.length).toBe(1);
  const dataset = saves[0]?.[1];
  expect(dataset).toMatchObject({
    name: 'Dataset',
    operation: 'dataset',
    connectorId: '',
    inputNodeIds: []
  });
  expect(saves[0]?.[0]).toMatchObject({
    id: 'n1',
    inputNodeIds: [dataset?.id],
    ports: { [dataset?.id ?? '']: { source: 'bottom', target: 'top' } }
  });
});

test('a keyboard connection can be cancelled, and a refused one says why', async ({ page }) => {
  await openGraph(page, [DATASET, OCR]);
  const pending = page.getByText('Connecting from Dataset. Choose a port on another node.');
  await port(page, 'Dataset bottom port').press('Enter');
  await expect(pending).toBeVisible();
  await port(page, 'Dataset bottom port').press('Enter');
  await expect(pending).toHaveCount(0);
  await port(page, 'OCR top port').press('Enter');
  await port(page, 'Dataset bottom port').press('Enter');
  await expect(page.getByText('Dataset cannot take an input.')).toBeVisible();
  await expect(page.locator('.svelte-flow__edge-path')).toHaveCount(0);
  await port(page, 'Dataset bottom port').press('Enter');
  await addByKeyboard(page, 'Display');
  await expect(pending).toHaveCount(0);
});

test('moves a Dataset node with the arrow keys and saves where it lands', async ({ page }) => {
  const saves = await openGraph(page, WIRED);
  await card(page, 'Dataset').press('Enter');
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('ArrowRight');
  await expect.poll(() => saves.at(-1)?.[0]?.position).toEqual({ x: 5, y: 10 });
});

for (const [way, remove] of [
  [
    'its delete button',
    (page: Page) => page.getByRole('button', { name: 'Delete Dataset' }).press('Enter')
  ],
  [
    'Backspace',
    async (page: Page) => {
      await card(page, 'Dataset').press('Enter');
      await page.keyboard.press('Backspace');
    }
  ]
] as const) {
  test(`deletes a Dataset node and its wire by keyboard with ${way}`, async ({ page }) => {
    const saves = await openGraph(page, WIRED);
    await expect(page.locator('.svelte-flow__edge-path')).toHaveCount(1);
    await remove(page);
    await expect(card(page, 'Dataset')).toHaveCount(0);
    await expect(page.locator('.svelte-flow__edge-path')).toHaveCount(0);
    await expect.poll(() => saves.at(-1)).toMatchObject([{ id: 'n1', inputNodeIds: [] }]);
  });
}

test('Backspace deletes no node the operator has not picked on the canvas', async ({ page }) => {
  await openGraph(page, WIRED);
  const nodes = page.locator('button.graph-node');
  // The panel opens on a node, which is not a pick on the canvas.
  await expect(card(page, 'Dataset')).toHaveAttribute('aria-pressed', 'true');
  await card(page, 'Dataset').press('Backspace');
  await card(page, 'OCR').press('Enter');
  await expect(card(page, 'OCR')).toHaveAttribute('aria-pressed', 'true');
  await addByKeyboard(page, 'Display');
  // The canvas is rebuilt for a new node, and the one it replaces lingers for a frame.
  await expect(page.locator('.graph-canvas .svelte-flow')).toHaveCount(1);
  await card(page, 'OCR').press('Backspace');
  await card(page, 'Display').press('Enter');
  await expect(nodes).toHaveCount(3);
});

const undoButton = (page: Page) => page.getByRole('button', { name: 'Undo' });
const clickPane = (page: Page) =>
  page.locator('.svelte-flow__pane').click({ position: { x: 10, y: 10 } });

async function drag(page: Page, name: string) {
  const box = await boxOf(card(page, name));
  await page.mouse.move(box.x + 40, box.y + 30);
  await page.mouse.down();
  await page.mouse.move(box.x + 40, box.y + 110, { steps: 5 });
  await page.mouse.up();
}

test('Backspace outside the canvas keeps the picked node', async ({ page }) => {
  await openGraph(page, WIRED);
  await card(page, 'OCR').press('Enter');
  await page.getByRole('tab', { name: 'Wiring' }).press('Backspace');
  await addButton(page).click();
  await page.getByRole('button', { name: 'Display Built-in' }).press('Backspace');
  await page.keyboard.press('Escape');
  await expect(card(page, 'OCR')).toBeVisible();
});

test('Undo does not bring back a pick the panel has moved on from', async ({ page }) => {
  await openGraph(page, WIRED);
  await card(page, 'Dataset').press('Enter');
  await addByKeyboard(page, 'Display');
  await expect(page.locator('.graph-canvas .svelte-flow')).toHaveCount(1);
  await clickPane(page);
  await undoButton(page).click();
  await expect(card(page, 'Display')).toHaveCount(0);
  await card(page, 'Dataset').press('Backspace');
  await page.getByRole('tab', { name: 'Wiring' }).click();
  await expect(card(page, 'Dataset')).toBeVisible();
});

test('a dragged node is not picked when the panel later lands on it', async ({ page }) => {
  const saves = await openGraph(page, WIRED);
  await drag(page, 'OCR');
  await expect.poll(() => saves.length).toBe(1);
  await page.getByRole('button', { name: 'Remove node' }).click();
  await expect(page.locator('.graph-canvas .svelte-flow')).toHaveCount(1);
  await expect(card(page, 'OCR')).toHaveAttribute('aria-pressed', 'true');
  await card(page, 'OCR').press('Backspace');
  await page.getByRole('tab', { name: 'Wiring' }).click();
  await expect(card(page, 'OCR')).toBeVisible();
});

test('Enter on a node frame picks it for every arrow press', async ({ page }) => {
  const saves = await openGraph(page, WIRED);
  await page.locator('.svelte-flow__node[data-id="n1"]').press('Enter');
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('ArrowDown');
  await expect.poll(() => saves.at(-1)?.[1]?.position).toEqual({ x: 400, y: 10 });
});

test('a run of arrow presses is one Undo step, and so is a drag', async ({ page }) => {
  const saves = await openGraph(page, WIRED);
  const at = () => saves.at(-1)?.[0]?.position;
  await card(page, 'Dataset').press('Enter');
  for (const key of ['ArrowDown', 'ArrowDown', 'ArrowDown']) await page.keyboard.press(key);
  await expect.poll(at).toEqual({ x: 0, y: 15 });
  await undoButton(page).click();
  await expect.poll(at).toEqual({ x: 0, y: 0 });
  await expect(undoButton(page)).toBeDisabled();

  await card(page, 'Dataset').press('Enter');
  await page.keyboard.press('ArrowDown');
  await drag(page, 'Dataset');
  await expect.poll(() => at()?.y).toBeGreaterThan(20);
  const dragged = at();
  await card(page, 'Dataset').press('ArrowDown');
  await expect.poll(() => at()?.y).toBe((dragged?.y ?? 0) + 5);
  for (const position of [dragged, { x: 0, y: 5 }, { x: 0, y: 0 }]) {
    await undoButton(page).click();
    await expect.poll(at).toEqual(position);
  }
  await expect(undoButton(page)).toBeDisabled();
});

test('the connecting hint stays while a clicked port is still waiting', async ({ page }) => {
  const display = { ...DATASET, id: 'v', name: 'Display', operation: 'display' };
  await openGraph(page, [DATASET, OCR, { ...display, position: { x: 400, y: 200 } }]);
  const handle = (id: string, side: string) =>
    page.locator(`.svelte-flow__handle.${side}[data-nodeid="${id}"]`);
  const pending = page.getByText('Connecting from Dataset. Choose a port on another node.');
  await handle('d', 'right').click();
  await handle('n1', 'bottom').dragTo(handle('v', 'top'));
  await expect(page.locator('.svelte-flow__edge-path')).toHaveCount(1);
  await expect(pending).toBeVisible();
  await clickPane(page);
  await expect(pending).toHaveCount(0);
});

const panel = (page: Page) => page.getByRole('complementary', { name: 'Node settings' });
const datasetSelect = (page: Page) => panel(page).getByLabel('Dataset', { exact: true });
const retrySwitch = (page: Page) =>
  panel(page).getByRole('switch', { name: 'Retry on rate limits' });

test('the panel saves the Dataset and the rate limit setting, and both survive a reload', async ({
  page
}) => {
  const saves = await openGraph(page, WIRED);
  await expect(retrySwitch(page)).toBeChecked();
  await expect(retrySwitch(page)).toHaveAccessibleDescription(
    'When off, a rate-limited Document fails and the rest continue.'
  );
  await expect(panel(page).getByLabel('Connector')).toHaveCount(0);
  await expect(panel(page).getByText('This node reads the Document.')).toHaveCount(0);
  await datasetSelect(page).click();
  await page.getByRole('option', { name: 'Receipts' }).click();
  await retrySwitch(page).press('Space');
  await expect
    .poll(() => saves.at(-1)?.[0])
    .toMatchObject({ datasetId: 'ds2', failOnRateLimit: true, connectorId: '' });
  await page.reload();
  await expect(datasetSelect(page)).toHaveText('Receipts');
  await expect(retrySwitch(page)).not.toBeChecked();

  await retrySwitch(page).click();
  await expect.poll(() => saves.at(-1)?.[0]?.failOnRateLimit).toBeUndefined();
  // Backspace in the panel is not a pick on the canvas.
  await retrySwitch(page).press('Backspace');
  await expect(card(page, 'Dataset')).toBeVisible();
  await undoButton(page).click();
  await expect(retrySwitch(page)).not.toBeChecked();
  await expect.poll(() => saves.at(-1)?.[0]?.failOnRateLimit).toBe(true);
});

test('with no Datasets the panel links to Test Data', async ({ page }) => {
  await openGraph(page, WIRED, () => []);
  await expect(panel(page).getByText('No Datasets yet.')).toBeVisible();
  await expect(datasetSelect(page)).toHaveCount(0);
  await expect(retrySwitch(page)).toBeChecked();
  await panel(page).getByRole('link', { name: 'Test Data' }).click();
  await expect(page).toHaveURL('/evaluations/test-data/');
});

test('while the Datasets load the panel says so and keeps the switch', async ({ page }) => {
  await openGraph(page, CHOSEN);
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route('**/api/v1/datasets', async (route) => {
    await held;
    await route.fallback();
  });
  await page.reload();
  await expect(panel(page).getByRole('status')).toHaveText('Loading Datasets…');
  await expect(retrySwitch(page)).toBeChecked();
  await expect(datasetSelect(page)).toHaveCount(0);
  release();
  await expect(datasetSelect(page)).toHaveText('Invoices');
});

test('a failed Dataset list keeps the saved choice and can be retried', async ({ page }) => {
  let down = true;
  const saves = await openGraph(page, CHOSEN, () => (down ? undefined : [INVOICES, RECEIPTS]));
  await expect(panel(page).getByRole('alert')).toHaveText(
    'Goldfin is unavailable right now. Try again.'
  );
  await expect(datasetSelect(page)).toHaveCount(0);
  await retrySwitch(page).click();
  await expect
    .poll(() => saves.at(-1)?.[0])
    .toMatchObject({ datasetId: 'ds1', failOnRateLimit: true });
  down = false;
  await panel(page).getByRole('button', { name: 'Retry', exact: true }).click();
  await expect(datasetSelect(page)).toHaveText('Invoices');
  await expect(panel(page).getByRole('alert')).toHaveCount(0);
  await expect(card(page, 'Dataset')).toContainText('Invoices · 48 Documents');
});

test('a chosen Dataset that is not listed is reported and kept', async ({ page }) => {
  const gone: SentNode[] = [
    { ...DATASET, datasetId: 'gone' },
    { ...OCR, inputNodeIds: ['d'] }
  ];
  const saves = await openGraph(page, gone);
  const missing = panel(page).getByText(
    'The chosen Dataset was not found. Choose another to save changes.'
  );
  await expect(missing).toBeVisible();
  await expect(datasetSelect(page)).toHaveText('Choose a Dataset');
  await page.getByRole('button', { name: 'Check paths' }).click();
  await expect(card(page, 'Dataset')).toContainText('Choose a Dataset');
  await retrySwitch(page).click();
  await expect.poll(() => saves.at(-1)?.[0]?.datasetId).toBe('gone');
  await datasetSelect(page).click();
  await page.getByRole('option', { name: 'Invoices' }).click();
  await expect(missing).toHaveCount(0);
  await expect.poll(() => saves.at(-1)?.[0]?.datasetId).toBe('ds1');
});

test('Datasets are read again on returning from Test Data', async ({ page }) => {
  let list = [] as (typeof INVOICES)[];
  await openGraph(page, WIRED, () => list);
  await panel(page).getByRole('link', { name: 'Test Data' }).click();
  // The editor outlives the URL change for a moment, and going back that early never reloads it.
  await expect(panel(page)).toHaveCount(0);
  list = [INVOICES];
  await page.goBack();
  await datasetSelect(page).click();
  await expect(page.getByRole('option')).toHaveText(['Invoices']);
});

test('the Sample tab does not offer a Dataset node an upstream sample', async ({ page }) => {
  await openGraph(page, WIRED);
  await panel(page).getByRole('tab', { name: 'Sample' }).click();
  await expect(
    panel(page).getByText('Check paths checks wiring without a Document.')
  ).toBeVisible();
  await expect(panel(page).getByText('Uses the upstream sample.')).toHaveCount(0);
});

test('the Dataset node shows the chosen Dataset and its Document count', async ({ page }) => {
  await openGraph(page, CHOSEN);
  const node = card(page, 'Dataset');
  await expect(node).toContainText('Invoices · 48 Documents');
  await expect(node).toHaveAccessibleName(/, Invoices · 48 Documents/);
  await datasetSelect(page).click();
  await page.getByRole('option', { name: 'Receipts' }).click();
  await expect(node).toContainText('Receipts · 1 Document');
  await expect(node).not.toContainText('Documents');
  await undoButton(page).click();
  await expect(node).toContainText('Invoices · 48 Documents');
});

test('a long Dataset name is cut short on the node and its count stays in view', async ({
  page
}) => {
  const name = 'Invoices from northern European suppliers, scanned with handwriting';
  await openGraph(page, CHOSEN, () => [{ ...INVOICES, name, documentCount: 200 }]);
  const node = card(page, 'Dataset');
  await expect(node.getByText('· 200 Documents')).toBeInViewport({ ratio: 1 });
  await expect(node.getByTitle(`${name} · 200 Documents`)).toBeVisible();
});
