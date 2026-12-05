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
  nodes: GraphNode[];
  createdAt: string;
  updatedAt: string;
}

const CREATED = '2026-01-01T00:00:00Z';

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

async function fulfillItemRoute(route: Route, graphs: Graph[], id: string, deletes: string[]): Promise<void> {
  if (route.request().method() === 'DELETE') {
    deletes.push(id);
    const index = graphs.findIndex(item => item.id === id);
    if (index >= 0) graphs.splice(index, 1);
    await route.fulfill({ status: 204, body: '' });
    return;
  }
  const graph = graphs.find(item => item.id === id);
  await route.fulfill(graph ? { json: graph } : { status: 404, json: { message: 'Workflow not found.' } });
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

async function mockGraphApi(page: Page, graphs: Graph[]): Promise<{ posts: Record<string, unknown>[]; deletes: string[] }> {
  const posts: Record<string, unknown>[] = [];
  const deletes: string[] = [];
  await page.route('**/api/v1/workflows**', async (route: Route) => {
    const path = new URL(route.request().url()).pathname;
    const id = path.split('/').filter(Boolean)[3] ?? '';
    if (id) await fulfillItemRoute(route, graphs, id, deletes);
    else await fulfillCollectionRoute(route, graphs, posts);
  });
  return { posts, deletes };
}

test('lists saved Node Graphs with their node count', async ({ page }) => {
  await mockGraphApi(page, seedGraphs());
  await page.goto('/graphs/');
  await expect(page.getByRole('heading', { name: 'Node Graphs', level: 1 })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Invoices', exact: true })).toBeVisible();
  await expect(page.getByText('2 nodes')).toBeVisible();
  await expect(page.getByText(/2026/)).toBeVisible();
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
  await expect(page.getByRole('heading', { name: 'Receipts', level: 1 })).toBeVisible();
  await expect(page.getByText('0 nodes saved.')).toBeVisible();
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
