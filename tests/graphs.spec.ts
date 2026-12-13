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
  const from = await page
    .locator('.svelte-flow__handle.source[data-nodeid="n2"][data-handleid="bottom"]')
    .boundingBox();
  const to = await page
    .locator('.svelte-flow__handle.target[data-nodeid="n1"][data-handleid="top"]')
    .boundingBox();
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
