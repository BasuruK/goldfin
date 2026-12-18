import assert from 'node:assert/strict';
import { expect, test, type Page, type Route } from '@playwright/test';

interface GraphNode {
  id: string;
  name: string;
  connectorId: string;
  inputNodeIds: string[];
}

interface Graph {
  id: string;
  name: string;
  color?: string;
  nodes: GraphNode[];
  createdAt: string;
  updatedAt: string;
}

const CREATED = '2026-01-01T00:00:00Z';

function graphNameInput(page: Page) {
  return page.getByRole('textbox', { name: /Node Graph name/ });
}

function seedGraphs(): Graph[] {
  return [
    {
      id: 'g1',
      name: 'Invoices',
      nodes: [
        { id: 'n1', name: 'OCR', connectorId: 'ocr', inputNodeIds: [] },
        { id: 'n2', name: 'Extract', connectorId: 'llm', inputNodeIds: ['n1'] }
      ],
      createdAt: CREATED,
      updatedAt: CREATED
    }
  ];
}

function patchFields(graph: Graph, body: Record<string, unknown>): void {
  if (typeof body.name === 'string') graph.name = body.name;
  if (typeof body.color === 'string') graph.color = body.color;
}

async function fulfillItemRoute(
  route: Route,
  graphs: Graph[],
  id: string,
  deletes: string[],
  puts: { id: string; body: Record<string, unknown> }[]
): Promise<void> {
  const method = route.request().method();
  if (method === 'DELETE') {
    deletes.push(id);
    const index = graphs.findIndex((item) => item.id === id);
    if (index >= 0) graphs.splice(index, 1);
    await route.fulfill({ status: 204, body: '' });
    return;
  }
  if (method === 'PUT' || method === 'PATCH') {
    const graph = graphs.find((item) => item.id === id);
    const body = route.request().postDataJSON() as Record<string, unknown>;
    if (!graph) {
      await route.fulfill({ status: 404, json: { message: 'Workflow not found.' } });
      return;
    }
    patchFields(graph, body);
    if (method === 'PUT') {
      puts.push({ id, body });
      if (Array.isArray(body.nodes)) graph.nodes = body.nodes as GraphNode[];
    }
    graph.updatedAt = '2026-06-02T00:00:00Z';
    await route.fulfill({ json: graph });
    return;
  }
  const graph = graphs.find((item) => item.id === id);
  await route.fulfill(
    graph ? { json: graph } : { status: 404, json: { message: 'Workflow not found.' } }
  );
}

async function fulfillCollectionRoute(
  route: Route,
  graphs: Graph[],
  posts: Record<string, unknown>[]
): Promise<void> {
  if (route.request().method() === 'GET') {
    await route.fulfill({ json: { workflows: graphs } });
    return;
  }
  const body = route.request().postDataJSON() as Record<string, unknown>;
  posts.push(body);
  if (typeof body.name !== 'string' || body.name.trim() === '') {
    await route.fulfill({ status: 400, json: { message: 'Invalid Workflow.' } });
    return;
  }
  const created: Graph = {
    id: `g${graphs.length + 1}`,
    name: body.name.trim(),
    nodes: [],
    createdAt: CREATED,
    updatedAt: CREATED
  };
  graphs.push(created);
  await route.fulfill({ status: 201, json: created });
}

const connectors = [
  {
    id: 'ocr',
    name: 'Azure OCR',
    providerType: 'azure_document_intelligence',
    baseUrl: 'https://ocr.example.cognitiveservices.azure.com',
    credentialLabel: 'key'
  },
  {
    id: 'llm',
    name: 'OpenAI',
    providerType: 'openai',
    baseUrl: 'https://api.openai.com/v1',
    llmApiMode: 'responses',
    models: [{ id: 'gpt-4o', enabled: true }],
    credentialLabel: 'key'
  }
];

const prompts = [
  {
    id: 'p1',
    name: 'Extract',
    createdAt: CREATED,
    latestVersion: { id: 'v1', version: 1, content: 'body', createdAt: CREATED }
  }
];

async function mockGraphApi(
  page: Page,
  graphs: Graph[]
): Promise<{
  posts: Record<string, unknown>[];
  deletes: string[];
  puts: { id: string; body: Record<string, unknown> }[];
}> {
  const posts: Record<string, unknown>[] = [];
  const deletes: string[] = [];
  const puts: { id: string; body: Record<string, unknown> }[] = [];
  await page.route('**/api/v1/connectors', async (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { connectors } });
    return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
  });
  await page.route('**/api/v1/prompts', async (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { prompts } });
    return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
  });
  await page.route('**/api/v1/workflows**', async (route: Route) => {
    const path = new URL(route.request().url()).pathname;
    const id = path.split('/').filter(Boolean)[3] ?? '';
    if (id) await fulfillItemRoute(route, graphs, id, deletes, puts);
    else await fulfillCollectionRoute(route, graphs, posts);
  });
  return { posts, deletes, puts };
}

test('shows saved Node Graphs with their node names, connections, and count', async ({ page }) => {
  await mockGraphApi(page, seedGraphs());
  await page.goto('/graphs/');
  await expect(page.getByRole('heading', { name: 'Node Graphs', level: 1 })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Invoices', exact: true })).toBeVisible();
  const preview = page.getByRole('list', { name: 'Node preview' });
  await expect(preview.getByText('OCR', { exact: true })).toBeVisible();
  await expect(preview.getByText('Extract', { exact: true })).toBeVisible();
  await expect(
    page.getByRole('img', { name: 'OCR connects to Extract', exact: true })
  ).toBeVisible();
  await expect(page.getByText('2 nodes')).toBeVisible();
  await expect(page.getByText(/2026/)).toBeVisible();
});

test('folds the nodes past the third into a stack on a folder with more than three', async ({
  page
}) => {
  const graphs = seedGraphs();
  graphs[0]?.nodes.push(
    { id: 'n3', name: 'Review', connectorId: 'llm', inputNodeIds: [] },
    { id: 'n4', name: 'Export', connectorId: 'llm', inputNodeIds: [] }
  );
  await mockGraphApi(page, graphs);
  await page.goto('/graphs/');
  const preview = page.getByRole('list', { name: 'Node preview' });
  await expect(preview.getByText('OCR', { exact: true })).toBeVisible();
  await expect(preview.getByText('Extract', { exact: true })).toBeVisible();
  await expect(preview.getByText('Review', { exact: true })).toBeVisible();
  await expect(preview.getByText('+1 more', { exact: true })).toBeVisible();
  await expect(preview.getByText('Export', { exact: true })).toHaveCount(0);
  // Export takes no input, so nothing wires the shown nodes to the stack.
  await expect(page.getByRole('img', { name: /OCR connects to Extract/ })).toBeVisible();
  await expect(page.getByRole('img', { name: /more/ })).toHaveCount(0);
  await expect(page.getByText('4 nodes')).toBeVisible();
});

test('wires the stack from the shown node that really connects to a folded one', async ({
  page
}) => {
  const graphs = seedGraphs();
  graphs[0]?.nodes.push(
    { id: 'n3', name: 'Review', connectorId: 'llm', inputNodeIds: [] },
    { id: 'n4', name: 'Export', connectorId: 'llm', inputNodeIds: ['n1'] }
  );
  await mockGraphApi(page, graphs);
  await page.goto('/graphs/');
  await expect(page.getByRole('img', { name: /OCR connects to the 1 more/ })).toBeVisible();
  await expect(
    page.getByRole('img', { name: /(Extract|Review) connects to the 1 more/ })
  ).toHaveCount(0);
});

test('the edit form saves a picked folder color and keeps it after a reload', async ({ page }) => {
  await mockGraphApi(page, seedGraphs());
  await page.goto('/graphs/');
  await page.getByRole('button', { name: 'Edit Invoices', exact: true }).click();
  await page.getByLabel('Folder color').fill('#ff8800');
  // The folder previews the colour before it is saved.
  await expect(page.locator('.graph-folder')).toHaveCSS('--folder-color', '#ff8800');
  const patch = page.waitForRequest(
    (request) =>
      request.method() === 'PATCH' && new URL(request.url()).pathname === '/api/v1/workflows/g1'
  );
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  assert.deepEqual((await patch).postDataJSON(), { color: '#ff8800' });
  await page.reload();
  await expect(page.locator('.graph-folder')).toHaveCSS('--folder-color', '#ff8800');
});

test('the edit badge renames a folder in place and Escape cancels an unsaved name', async ({
  page
}) => {
  await mockGraphApi(page, seedGraphs());
  await page.goto('/graphs/');
  await page.getByRole('button', { name: 'Edit Invoices', exact: true }).click();
  const input = graphNameInput(page);
  await expect(input).toBeFocused();
  await expect(input).toHaveValue('Invoices');
  await input.fill('Discarded name');
  await input.press('Escape');
  await expect(input).toBeHidden();
  await expect(page.getByRole('button', { name: 'Edit Invoices', exact: true })).toBeFocused();

  await page.getByRole('button', { name: 'Edit Invoices', exact: true }).click();
  await input.fill('Paid invoices');
  const patch = page.waitForRequest(
    (request) =>
      request.method() === 'PATCH' && new URL(request.url()).pathname === '/api/v1/workflows/g1'
  );
  await input.press('Enter');
  assert.deepEqual((await patch).postDataJSON(), { name: 'Paid invoices' });
  await expect(page.getByRole('link', { name: 'Paid invoices', exact: true })).toBeVisible();
  await expect(
    page.getByRole('list', { name: 'Node preview' }).getByText('Extract', { exact: true })
  ).toBeVisible();
  await expect(page).toHaveURL(/\/graphs\/$/);
  await page.reload();
  await page.getByRole('link', { name: 'Paid invoices', exact: true }).click();
  await expect(page).toHaveURL(/\/graphs\/editor\/\?id=g1$/);
});

test('shows an empty state when no Node Graph exists', async ({ page }) => {
  await mockGraphApi(page, []);
  await page.goto('/graphs/');
  await expect(page.getByText('Create a Node Graph to start wiring nodes together.')).toBeVisible();
});

test('creates a Node Graph and opens its editor route', async ({ page }) => {
  const { posts } = await mockGraphApi(page, seedGraphs());
  await page.goto('/graphs/');
  await page.getByRole('button', { name: 'New node graph', exact: true }).click();
  await page.getByLabel('Node Graph name').fill('Receipts');
  await page.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(page).toHaveURL(/\/graphs\/editor\/\?id=g2$/);
  assert.deepEqual(posts, [{ name: 'Receipts', nodes: [] }]);
  await expect(graphNameInput(page)).toHaveValue('Receipts');
  await expect(page.getByRole('button', { name: 'Add node', exact: true })).toBeVisible();
});

test('Node settings resize from the right and reopen at the chosen width', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockGraphApi(page, seedGraphs());
  await page.goto('/graphs/editor/?id=g1');
  const settings = page.getByRole('complementary', { name: 'Node settings' });
  await expect(settings).toBeVisible();
  const width = (await settings.boundingBox())!.width;
  await page.getByRole('button', { name: 'Resize Node settings' }).press('ArrowLeft');
  await page.getByRole('button', { name: 'Hide Node settings' }).click();
  await expect(settings).toBeHidden();
  await page.getByRole('button', { name: 'Show Node settings' }).click();
  expect((await settings.boundingBox())!.width).toBe(width + 16);
});

test('editor autosaves after a valid rename', async ({ page }) => {
  const graphs: Graph[] = [
    { id: 'g1', name: 'Invoices', nodes: [], createdAt: CREATED, updatedAt: CREATED }
  ];
  const { puts } = await mockGraphApi(page, graphs);
  await page.goto('/graphs/editor/?id=g1');
  await graphNameInput(page).fill('Invoices revised');
  await expect.poll(() => puts.length, { timeout: 5_000 }).toBeGreaterThan(0);
  assert.equal(puts.at(-1)?.body.name, 'Invoices revised');
});

test('shows not-saved reason for an invalid graph name', async ({ page }) => {
  const graphs = seedGraphs();
  await mockGraphApi(page, graphs);
  await page.goto('/graphs/editor/?id=g1');
  await graphNameInput(page).fill('   ');
  await page.getByRole('button', { name: 'Add node', exact: true }).click();
  await expect(page.getByText(/Not saved:/i)).toBeVisible({ timeout: 5_000 });
});

test('refuses an empty Node Graph name without calling the API', async ({ page }) => {
  const { posts } = await mockGraphApi(page, seedGraphs());
  await page.goto('/graphs/');
  await page.getByRole('button', { name: 'New node graph', exact: true }).click();
  await page.getByLabel('Node Graph name').fill('   ');
  await page.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(page.getByRole('alert')).toHaveText('Enter a name for the Node Graph.');
  assert.equal(posts.length, 0);
  await expect(page).toHaveURL(/\/graphs\/$/);
});

test('editor draws edges between wired nodes', async ({ page }) => {
  await mockGraphApi(page, seedGraphs());
  await page.goto('/graphs/editor/?id=g1');
  await expect(page.getByRole('button', { name: 'Add node', exact: true })).toBeVisible();
  await expect.poll(() => page.locator('.svelte-flow__edge-path').count()).toBe(1);
  const arrow = page.locator('.svelte-flow__edge-wrapper marker');
  await expect(arrow).toHaveAttribute('refX', '9');
  await expect(arrow.locator('path')).toHaveAttribute('d', /L9 6/);
  // Regression guard: global `svg { max-width: 100% }` must not collapse edge SVGs to width 0.
  const box = await page.locator('svg.svelte-flow__edge-wrapper').first().boundingBox();
  assert.ok(
    box && box.width > 0 && box.height > 0,
    `expected non-zero edge SVG box, got ${JSON.stringify(box)}`
  );
});

test('editor refuses wiring into an OCR node and says why', async ({ page }) => {
  const { puts } = await mockGraphApi(page, seedGraphs());
  await page.goto('/graphs/editor/?id=g1');
  await expect.poll(() => page.locator('.svelte-flow__edge-path').count()).toBe(1);
  const from = await page.locator('.svelte-flow__handle.right[data-nodeid="n2"]').boundingBox();
  const to = await page.locator('.svelte-flow__handle.left[data-nodeid="n1"]').boundingBox();
  assert.ok(from && to, 'expected both handles to be measurable');
  await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2);
  await page.mouse.down();
  await page.mouse.move(to.x + to.width / 2, to.y + to.height / 2, { steps: 12 });
  await page.mouse.up();
  await expect(page.getByText('OCR nodes cannot take upstream inputs.')).toBeVisible();
  await expect.poll(() => page.locator('.svelte-flow__edge-path').count()).toBe(1);
  assert.equal(puts.length, 0);
});

test('deletes a Node Graph after confirmation', async ({ page }) => {
  const { deletes } = await mockGraphApi(page, seedGraphs());
  await page.goto('/graphs/');
  await page.getByRole('button', { name: 'Delete Invoices', exact: true }).click();
  await page.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(page.getByRole('link', { name: 'Invoices', exact: true })).toHaveCount(0);
  assert.deepEqual(deletes, ['g1']);
  await page.reload();
  await expect(page.getByText('Create a Node Graph to start wiring nodes together.')).toBeVisible();
});

test('editor rewires four-sided nodes, checks paths and saves an inactive Display', async ({
  page
}) => {
  const graphs = seedGraphs();
  Object.assign(graphs[0]!.nodes[1]!, { modelId: 'gpt-4o', promptId: 'p1' });
  const { puts } = await mockGraphApi(page, graphs);
  await page.goto('/graphs/editor/?id=g1');
  await page.getByRole('button', { name: 'Disconnect OCR → Extract' }).click();
  await expect(page.locator('.svelte-flow__edge-path')).toHaveCount(0);
  const port = (id: string, side: string) =>
    page.locator('.svelte-flow__handle.' + side + '[data-nodeid="' + id + '"]');
  await port('n1', 'right').dragTo(port('n2', 'left'));
  await expect(page.locator('.svelte-flow__edge-path')).toHaveCount(1);
  await page.getByRole('button', { name: 'Check paths' }).click();
  await expect(page.getByText('2 / 2 passed')).toBeVisible();
  await expect.poll(() => puts.length).toBeGreaterThan(0);
  assert.deepEqual((puts.at(-1)?.body.nodes as { ports?: unknown }[])[1]?.ports, {
    n1: { source: 'right', target: 'left' }
  });
  await page.getByRole('button', { name: 'Add node', exact: true }).click();
  await page.getByRole('button', { name: 'Display Built-in' }).click();
  await page.getByRole('switch', { name: 'Active' }).click();
  await port('n2', 'bottom').dragTo(
    page
      .locator('.svelte-flow__node')
      .filter({ hasText: 'Display #1' })
      .locator('.svelte-flow__handle.top')
  );
  await expect.poll(() => puts.length).toBeGreaterThan(1);
  await page.reload();
  await expect(page.getByRole('button', { name: 'Delete Display' })).toBeVisible();
  await expect(page.locator('.graph-node').filter({ hasText: 'Off' })).toHaveCount(1);
  await page.getByRole('button', { name: 'Delete Display' }).click();
  await expect(page.locator('.graph-node')).toHaveCount(2);
  await page.getByRole('button', { name: 'Undo' }).click();
  await expect(page.locator('.graph-node')).toHaveCount(3);
});

test('checks TOON samples without a Probe and blocks downstream nodes on malformed input', async ({
  page
}) => {
  const graphs = seedGraphs();
  const nodes = graphs[0]!.nodes;
  Object.assign(nodes[0]!, { position: { x: 0, y: 0 } });
  Object.assign(nodes[1]!, {
    position: { x: 250, y: 50 },
    modelId: 'gpt-4o',
    promptId: 'p1',
    format: 'toon',
    ports: { n1: { source: 'right', target: 'left' } }
  });
  const converter = {
    id: 'c',
    name: 'Convert',
    connectorId: '',
    operation: 'toon-json',
    inputNodeIds: ['n2'],
    position: { x: 500, y: 0 },
    ports: { n2: { source: 'right', target: 'left' } }
  };
  const display = {
    id: 'd',
    name: 'Invoice',
    connectorId: '',
    operation: 'display',
    displayId: 1,
    inputNodeIds: ['c'],
    position: { x: 500, y: 180 }
  };
  nodes.push(converter, display);
  const { puts } = await mockGraphApi(page, graphs);
  let probes = 0;
  await page.route('**/probe', (route) => {
    probes++;
    return route.abort();
  });
  await page.route('**/workflows/check-toon', (route) => {
    const samples = route.request().postDataJSON() as Record<string, string>;
    return route.fulfill({ json: { invalid: samples.n2 === 'broken' ? ['n2'] : [] } });
  });
  await page.setViewportSize({ width: 1440, height: 850 });
  await page.goto('/graphs/editor/?id=g1');
  const check = page.getByRole('button', { name: 'Check paths' });
  await check.click();
  await expect(page.getByText('4 / 4 passed')).toBeVisible();
  const before = await page.locator('.svelte-flow__edge-path').first().getAttribute('d');
  const card = page.locator('button.graph-node').filter({ hasText: 'Extract' });
  const box = await card.boundingBox();
  assert.ok(box);
  await page.mouse.move(box.x + 40, box.y + 30);
  await page.mouse.down();
  await page.mouse.move(box.x + 40, box.y + 140, { steps: 12 });
  await page.mouse.up();
  await expect
    .poll(() => page.locator('.svelte-flow__edge-path').first().getAttribute('d'))
    .not.toBe(before);
  await expect.poll(() => puts.length).toBe(1);
  await check.click();
  await expect(page.getByText('4 / 4 passed')).toBeVisible();
  await page.getByRole('tab', { name: 'Sample' }).click();
  await page.getByLabel(/Sample response/).fill('broken');
  await expect(page.getByText('4 / 4 passed')).toHaveCount(0);
  await check.click();
  await expect(
    page.locator('.graph-node-status').filter({ hasText: 'Blocked upstream' })
  ).toHaveCount(2);
  assert.equal(probes, 0);
  assert.equal(puts.length, 1);
});

test('canvas picker searches by name or type and adds the chosen node', async ({ page }) => {
  await mockGraphApi(page, seedGraphs());
  await page.route('**/api/v1/connectors', (route) =>
    route.fulfill({
      json: {
        connectors: [
          ...connectors,
          {
            id: 'web',
            providerType: 'web_request',
            baseUrl: 'https://example.org',
            name: 'northwind-industries-holdings-international-invoice-extraction-production'
          }
        ]
      }
    })
  );
  await page.goto('/graphs/editor/?id=g1');
  const add = page
    .getByRole('region', { name: 'Node Graph canvas' })
    .getByRole('button', { name: 'Add node' });
  await add.click();
  const picker = page.getByRole('dialog', { name: 'Add node' });
  const search = picker.getByLabel('Search nodes');
  await expect(search).toBeFocused();
  await expect(picker.getByText('OCR', { exact: true })).toBeVisible();
  await search.fill('web');
  await expect(picker.getByRole('button', { name: /northwind.*WEB/ })).toBeVisible();
  await search.fill('missing');
  await expect(picker.getByRole('status')).toHaveText('No matching nodes.');
  await page.keyboard.press('Escape');
  await expect(add).toBeFocused();
  await add.press('Enter');
  await expect(search).toHaveValue('');
  await search.fill('openai');
  await search.press('Tab');
  const llm = picker.getByRole('button', { name: 'OpenAI LLM' });
  await expect(llm).toBeFocused();
  await llm.press('Enter');
  await expect(picker).toBeHidden();
  await expect(page.getByLabel('Node name')).toHaveValue('OpenAI');
});

test('graph actions share a separate row above the canvas', async ({ page }) => {
  await mockGraphApi(page, seedGraphs());
  await page.goto('/graphs/editor/?id=g1');
  const actions = page.getByRole('group', { name: 'Graph actions' });
  const undo = actions.getByRole('button', { name: 'Undo' });
  const check = actions.getByRole('button', { name: 'Check paths' });
  await expect(undo).toBeDisabled();
  await expect(check).toBeEnabled();
  await expect(undo.locator('svg')).toBeVisible();
  await expect(check.locator('.icon')).toBeVisible();
  expect((await undo.boundingBox())!.y).toEqual((await check.boundingBox())!.y);
  expect((await actions.boundingBox())!.y).toBeLessThan(
    (await page.locator('.graph-canvas').boundingBox())!.y
  );
});

test('a single File feeds OCR and the LLM without storing a Document', async ({ page }) => {
  const graphs = seedGraphs();
  Object.assign(graphs[0]!.nodes[1]!, { modelId: 'gpt-4o', promptId: 'p1' });
  const { puts } = await mockGraphApi(page, graphs);
  await page.goto('/graphs/editor/?id=g1');
  const add = page.getByRole('button', { name: 'Add node', exact: true });
  await add.click();
  const file = page.getByRole('button', { name: 'File Built-in' });
  await file.click();
  await expect(page.getByText(/Choose the Document in Workflows/)).toBeVisible();
  await expect(page.locator('input[type=file]')).toHaveCount(0);
  await add.click();
  await expect(file).toBeDisabled();
  await page.keyboard.press('Escape');
  const check = page.getByRole('button', { name: 'Check paths' });
  await check.click();
  await expect(page.locator('.graph-node').filter({ hasText: 'Connect File to OCR.' })).toHaveCount(
    1
  );
  await expect(page.locator('.graph-node')).toHaveCount(3);
  const output = page
    .locator('.svelte-flow__node')
    .filter({ has: page.getByRole('button', { name: 'Delete File' }) })
    .locator('.svelte-flow__handle.right');
  await output.dragTo(page.locator('.svelte-flow__handle.left[data-nodeid="n1"]'));
  await output.dragTo(page.locator('.svelte-flow__handle.right[data-nodeid="n2"]'));
  await expect(page.locator('.svelte-flow__edge-path')).toHaveCount(3);
  await check.click();
  await expect(page.getByText('3 / 3 passed')).toBeVisible();
  await expect
    .poll(() => puts.at(-1)?.body.nodes)
    .toMatchObject([
      { inputNodeIds: [expect.any(String)] },
      { inputNodeIds: ['n1', expect.any(String)] },
      { operation: 'file', name: 'File', connectorId: '', inputNodeIds: [] }
    ]);
  await page.reload();
  await expect(page.getByRole('button', { name: 'Delete File' })).toBeVisible();
  await expect(page.locator('.svelte-flow__edge-path')).toHaveCount(3);
});

test('switching to OCR keeps only the File input and its ports', async ({ page }) => {
  const graphs = seedGraphs();
  const nodes = graphs[0]!.nodes;
  const file = { id: 'f', operation: 'file', name: 'File', connectorId: '', inputNodeIds: [] };
  const ports = { f: { source: 'bottom', target: 'left' } };
  nodes.push(file);
  nodes[0]!.inputNodeIds = ['f'];
  Object.assign(nodes[1]!, {
    inputNodeIds: ['n1', 'f'],
    modelId: 'gpt-4o',
    promptId: 'p1',
    format: 'json',
    ports: { ...ports, n1: { source: 'right', target: 'top' } }
  });
  const { puts } = await mockGraphApi(page, graphs);
  await page.goto('/graphs/editor/?id=g1');
  await page.getByLabel('Connector', { exact: true }).click();
  await page.getByRole('option', { name: 'Azure OCR' }).click();
  await expect(page.locator('.svelte-flow__edge-path')).toHaveCount(2);
  await expect.poll(() => puts.length).toBe(1);
  const saved = (puts[0]!.body.nodes as GraphNode[])[1]!;
  expect(saved).toMatchObject({ connectorId: 'ocr', inputNodeIds: ['f'] });
  expect(saved).toHaveProperty('ports', ports);
  expect(saved).not.toHaveProperty('format');
});
