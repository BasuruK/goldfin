import assert from 'node:assert/strict';
import { expect, test, type Locator, type Page, type Request, type Route } from '@playwright/test';

interface WfNode {
  id: string;
  name: string;
  connectorId: string;
  modelId?: string;
  promptId?: string;
  inputNodeIds: string[];
}

interface Workflow {
  id: string;
  name: string;
  nodes: WfNode[];
  createdAt: string;
  updatedAt: string;
}

const CREATED = '2026-01-01T00:00:00Z';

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

const prompts = [{ id: 'p1', name: 'Extract', createdAt: CREATED, latestVersion: { id: 'v1', version: 1, content: 'body', createdAt: CREATED } }];

type RouteRecord = (request: Request) => unknown;

async function workflowNotFound(route: Route): Promise<void> {
  await route.fulfill({ status: 404, json: { message: 'Workflow not found.' } });
}

async function fulfillWorkflowItemRoute(
  route: Route,
  workflows: Workflow[],
  record: RouteRecord
): Promise<void> {
  const request = route.request();
  const path = new URL(request.url()).pathname;
  const id = path.split('/').filter(Boolean)[3] ?? '';
  const wf = workflows.find(item => item.id === id);
  if (path.endsWith('/probe')) {
    record(request);
    await route.fulfill({ json: { workflowId: id, nodes: defaultProbeNodes(wf?.nodes ?? []) } });
    return;
  }
  const method = request.method();
  if (method === 'GET') {
    if (!wf) await workflowNotFound(route);
    else await route.fulfill({ json: wf });
    return;
  }
  if (!wf) {
    await workflowNotFound(route);
    return;
  }
  if (method === 'PUT') {
    const body = record(request) as { name: string; nodes: WfNode[] };
    wf.name = body.name;
    wf.nodes = body.nodes;
    await route.fulfill({ json: wf });
    return;
  }
  if (method === 'DELETE') {
    record(request);
    workflows.splice(workflows.indexOf(wf), 1);
    await route.fulfill({ status: 204, body: '' });
    return;
  }
  await route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
}

function defaultProbeNodes(nodes: WfNode[]) {
  return nodes.map(node => {
    if (node.name === 'OCR') {
      return {
        nodeId: node.id,
        nodeName: node.name,
        kind: 'ocr',
        status: 'completed',
        text: 'Known OCR text',
        durationMs: 10
      };
    }
    return {
      nodeId: node.id,
      nodeName: node.name,
      kind: 'llm',
      modelId: 'gpt-4o',
      status: 'completed',
      text: 'Parsed LLM text',
      promptVersion: 1,
      durationMs: 20,
      usage: { inputTokens: 1433, outputTokens: 320, totalTokens: 1753 }
    };
  });
}

const JSON_PROBE_TEXT = '{"total":6200.00,"gap":null,"items":[1,null]}';

async function saveLinearWorkflow(page: Page) {
  await startDraft(page);
  await addOcrNode(page);
  await addLlmNode(page);
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByText('Invoices is saved.', { exact: true })).toBeVisible();
}

async function attachFixtureDocument(page: Page) {
  await page.getByLabel('Document', { exact: true }).setInputFiles({
    name: 'invoice.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('%PDF-1.4')
  });
}

async function mockWorkflowFixtures(page: Page) {
  const workflows: Workflow[] = [];
  const writes: { method: string; path: string; body: unknown }[] = [];
  prompts[0] = {
    id: 'p1',
    name: 'Extract',
    createdAt: CREATED,
    latestVersion: { id: 'v1', version: 1, content: 'body', createdAt: CREATED }
  };

  await page.route('**/api/v1/connectors', async route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { connectors } });
    return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
  });
  await page.route('**/api/v1/prompts', async route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { prompts } });
    return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
  });
  await page.route('**/api/v1/prompts/*/versions', async route => {
    if (route.request().method() !== 'POST') {
      return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
    }
    const body = record(route.request()) as { content: string };
    const latest = { id: 'v2', version: 2, content: body.content, createdAt: CREATED };
    prompts[0] = { ...prompts[0]!, latestVersion: latest };
    return route.fulfill({
      json: {
        id: prompts[0].id,
        name: prompts[0].name,
        createdAt: prompts[0].createdAt,
        latestVersion: latest
      }
    });
  });

  const record = (request: Request) => {
    let body: unknown = null;
    const postData = request.postData();
    if (postData) {
      try {
        body = JSON.parse(postData) as unknown;
      } catch {
        body = null;
      }
    }
    writes.push({ method: request.method(), path: new URL(request.url()).pathname, body });
    return body;
  };

  await page.route('**/api/v1/workflows', async route => {
    const request = route.request();
    if (request.method() === 'GET') return route.fulfill({ json: { workflows } });
    if (request.method() === 'POST') {
      const body = record(request) as { name: string; nodes: WfNode[] };
      const wf: Workflow = {
        id: `w${workflows.length + 1}`,
        name: body.name,
        nodes: body.nodes,
        createdAt: CREATED,
        updatedAt: CREATED
      };
      workflows.push(wf);
      return route.fulfill({ status: 201, json: wf });
    }
    return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
  });

  await page.route('**/api/v1/workflows/**', route => fulfillWorkflowItemRoute(route, workflows, record));

  return { workflows, writes };
}

async function startDraft(page: Page) {
  await page.goto('/workflows/');
  await page.locator('.workflows-toolbar').getByRole('button', { name: 'New workflow', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Graph', exact: true })).toBeVisible();
  await page.getByRole('textbox', { name: 'Workflow name' }).fill('Invoices');
}

function editor(page: Page): Locator {
  return page.locator('.wf-node');
}

async function openConnection(card: Locator) {
  const connection = card.locator('details.wf-connection');
  const isOpen = await connection.evaluate(el => el.hasAttribute('open'));
  if (!isOpen) await card.locator('summary', { hasText: 'Connection' }).click();
}

async function wireUpstreamIfListed(card: Locator, name: string) {
  const box = card.locator('.wf-input-pool').getByRole('checkbox', { name, exact: true });
  if ((await box.count()) === 0) return;
  await box.click({ noWaitAfter: true });
}

async function waitProbeFinished(page: Page) {
  await expect(page.locator('.wf-bar').getByText('Probe finished', { exact: true })).toBeVisible({
    timeout: 15_000
  });
}

async function ensureProbePanelOpen(page: Page) {
  const show = page.getByRole('button', { name: 'Show Probe panel' });
  if (await show.isVisible()) await show.click();
}

async function clickRunProbe(page: Page) {
  const foot = page.getByRole('button', { name: 'Run Probe', exact: true });
  if (await foot.isVisible()) {
    await foot.click();
    return;
  }
  await page.getByRole('region', { name: 'Result column' }).getByRole('button', { name: 'Run', exact: true }).click();
}

async function selectDagNode(page: Page, name: string) {
  await page.locator('button.graph-node').filter({ hasText: name }).first().click();
}

function workflowIdFromProbeUrl(url: string): string {
  return new URL(url).pathname.split('/').filter(Boolean)[3] ?? 'w1';
}

async function addOcrNode(page: Page) {
  await page.getByRole('button', { name: 'Add node', exact: true }).click();
  const card = editor(page);
  await card.getByLabel('Node name', { exact: true }).fill('OCR');
  await openConnection(card);
  await card.getByRole('button', { name: 'Connector', exact: true }).click();
  await page.getByRole('option', { name: 'Azure OCR', exact: true }).click();
}

async function addLlmNode(page: Page, extraInput?: string) {
  await page.getByRole('button', { name: 'Add node', exact: true }).click();
  const card = editor(page);
  await card.getByLabel('Node name', { exact: true }).fill('Extract');
  await openConnection(card);
  await card.getByRole('button', { name: 'Connector', exact: true }).click();
  await page.getByRole('option', { name: 'OpenAI', exact: true }).click();
  await card.getByRole('button', { name: 'Prompt', exact: true }).click();
  await page.getByRole('option', { name: 'Extract', exact: true }).click();
  await wireUpstreamIfListed(card, 'OCR');
  if (extraInput) await wireUpstreamIfListed(card, extraInput);
}

test('creates and saves a linear Workflow', async ({ page }) => {
  const { writes } = await mockWorkflowFixtures(page);
  await startDraft(page);
  await addOcrNode(page);
  await addLlmNode(page);
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByText('Invoices is saved.', { exact: true })).toBeVisible();
  expect(writes.some(entry => entry.method === 'POST' && entry.path === '/api/v1/workflows')).toBe(true);
});

test('reorders fan-in inputs with move up and move down', async ({ page }) => {
  const { writes } = await mockWorkflowFixtures(page);
  await startDraft(page);
  await addOcrNode(page);
  await page.getByRole('button', { name: 'Add node', exact: true }).click();
  let card = editor(page);
  await card.getByLabel('Node name', { exact: true }).fill('Summary');
  await openConnection(card);
  await card.getByRole('button', { name: 'Connector', exact: true }).click();
  await page.getByRole('option', { name: 'OpenAI', exact: true }).click();
  await card.getByRole('button', { name: 'Prompt', exact: true }).click();
  await page.getByRole('option', { name: 'Extract', exact: true }).click();
  await wireUpstreamIfListed(card, 'OCR');
  await addLlmNode(page, 'Summary');
  card = editor(page);
  const llm = card;
  await expect(llm.getByRole('button', { name: /Move Summary up in input order/i })).toBeVisible();
  await llm.getByRole('button', { name: /Move Summary up in input order/i }).click();
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByText('Invoices is saved.', { exact: true })).toBeVisible();
  const create = writes.find(entry => entry.method === 'POST' && entry.path === '/api/v1/workflows') as {
    body: { nodes: WfNode[] };
  };
  const extract = create.body.nodes.find(node => node.name === 'Extract');
  const summary = create.body.nodes.find(node => node.name === 'Summary');
  const ocr = create.body.nodes.find(node => node.name === 'OCR');
  assert.ok(extract && summary && ocr);
  assert.deepEqual(extract.inputNodeIds, [summary.id, ocr.id]);
});

test('shows a cycle validation error before save', async ({ page }) => {
  const { writes } = await mockWorkflowFixtures(page);
  await startDraft(page);
  await addOcrNode(page);
  await page.getByRole('button', { name: 'Add node', exact: true }).click();
  let card = editor(page);
  await card.getByLabel('Node name', { exact: true }).fill('B');
  await openConnection(card);
  await card.getByRole('button', { name: 'Connector', exact: true }).click();
  await page.getByRole('option', { name: 'OpenAI', exact: true }).click();
  await card.getByRole('button', { name: 'Prompt', exact: true }).click();
  await page.getByRole('option', { name: 'Extract', exact: true }).click();
  await wireUpstreamIfListed(card, 'OCR');

  await page.getByRole('button', { name: 'Add node', exact: true }).click();
  card = editor(page);
  await card.getByLabel('Node name', { exact: true }).fill('C');
  await openConnection(card);
  await card.getByRole('button', { name: 'Connector', exact: true }).click();
  await page.getByRole('option', { name: 'OpenAI', exact: true }).click();
  await card.getByRole('button', { name: 'Prompt', exact: true }).click();
  await page.getByRole('option', { name: 'Extract', exact: true }).click();
  await card.locator('.wf-input-pool').getByRole('checkbox', { name: 'B', exact: true }).click();

  await page.getByRole('button', { name: /^B, LLM node/ }).click();
  card = editor(page);
  await expect(card.getByLabel('Node name', { exact: true })).toHaveValue('B');
  await card.locator('.wf-input-pool').getByRole('checkbox', { name: 'C', exact: true }).click();

  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByRole('alert').filter({ hasText: /cycle/i }).first()).toBeVisible();
  expect(writes.filter(entry => entry.method === 'POST')).toHaveLength(0);
});

test('runs a Workflow Probe and renders node outputs', async ({ page }) => {
  await mockWorkflowFixtures(page);
  await startDraft(page);
  await addOcrNode(page);
  await addLlmNode(page);
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await page.getByLabel('Document', { exact: true }).setInputFiles({
    name: 'invoice.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('%PDF-1.4')
  });
  await clickRunProbe(page);
  await page.locator('.graph-node').filter({ hasText: 'OCR' }).click();
  await expect(page.getByText('Known OCR text')).toBeVisible({ timeout: 15_000 });
  await page.locator('.graph-node').filter({ hasText: 'Extract' }).click();
  await expect(page.getByText('Parsed LLM text')).toBeVisible();
  await expect(page.getByRole('region', { name: 'Result column' }).getByText('Prompt v1', { exact: true })).toBeVisible();
});

test('shows stopReason on an incomplete LLM node', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  await page.route('**/api/v1/workflows/**/probe', async route => {
    const path = new URL(route.request().url()).pathname;
    const id = path.split('/').filter(Boolean)[3] ?? 'w1';
    const wf = workflows.find(item => item.id === id);
    const ocr = wf?.nodes.find(node => node.name === 'OCR');
    const extract = wf?.nodes.find(node => node.name === 'Extract');
    await route.fulfill({
      json: {
        workflowId: id,
        nodes: [
          {
            nodeId: ocr?.id ?? 'ocr',
            nodeName: 'OCR',
            kind: 'ocr',
            status: 'completed',
            text: 'text',
            durationMs: 1
          },
          {
            nodeId: extract?.id ?? 'llm',
            nodeName: 'Extract',
            kind: 'llm',
            status: 'incomplete',
            stopReason: 'max_output_tokens',
            text: 'partial',
            promptVersion: 2,
            durationMs: 2
          }
        ]
      }
    });
  });
  await startDraft(page);
  await addOcrNode(page);
  await addLlmNode(page);
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await page.getByLabel('Document', { exact: true }).setInputFiles({
    name: 'invoice.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('%PDF-1.4')
  });
  await clickRunProbe(page);
  await expect(page.getByText('Stopped: Output token limit')).toBeVisible();
  await expect(page.getByText('max_output_tokens')).toBeVisible();
  await expect(page.getByText('partial')).toBeVisible();
  await expect(page.getByText('Prompt v2')).toBeVisible();
});

test('shows fail-fast error output without fabricated text', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  await page.route('**/api/v1/workflows/**/probe', async route => {
    const path = new URL(route.request().url()).pathname;
    const id = path.split('/').filter(Boolean)[3] ?? 'w1';
    const wf = workflows.find(item => item.id === id);
    const ocr = wf?.nodes.find(node => node.name === 'OCR');
    await route.fulfill({
      json: {
        workflowId: id,
        nodes: [
          {
            nodeId: ocr?.id ?? 'ocr',
            nodeName: 'OCR',
            kind: 'ocr',
            status: 'failed',
            error: 'OCR failed.',
            durationMs: 3
          }
        ]
      }
    });
  });
  await startDraft(page);
  await addOcrNode(page);
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await page.getByLabel('Document', { exact: true }).setInputFiles({
    name: 'invoice.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('%PDF-1.4')
  });
  await clickRunProbe(page);
  await expect(page.getByRole('alert').filter({ hasText: 'OCR failed.' })).toBeVisible();
  await expect(page.getByText('Parsed LLM text')).toHaveCount(0);
});

test('updates a saved Workflow with PUT', async ({ page }) => {
  const { writes } = await mockWorkflowFixtures(page);
  await startDraft(page);
  await addOcrNode(page);
  await addLlmNode(page);
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByText('Invoices is saved.', { exact: true })).toBeVisible();
  await page.getByRole('textbox', { name: 'Workflow name' }).fill('Invoices v2');
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByText('Invoices v2 is saved.', { exact: true })).toBeVisible();
  expect(writes.some(entry => entry.method === 'PUT' && entry.path === '/api/v1/workflows/w1')).toBe(true);
});

test('deletes a saved Workflow after confirmation', async ({ page }) => {
  const { workflows, writes } = await mockWorkflowFixtures(page);
  workflows.push({
    id: 'w1',
    name: 'Legacy',
    createdAt: CREATED,
    updatedAt: CREATED,
    nodes: [{ id: 'n1', name: 'OCR', connectorId: 'ocr', inputNodeIds: [] }]
  });
  await page.goto('/workflows/');
  await page.getByLabel('Saved workflow', { exact: true }).click();
  await page.getByRole('option', { name: 'Legacy', exact: true }).click();
  await page.getByRole('button', { name: 'Delete workflow', exact: true }).click();
  await page.getByRole('button', { name: 'Delete', exact: true }).click();
  expect(writes.some(entry => entry.method === 'DELETE' && entry.path === '/api/v1/workflows/w1')).toBe(true);
  assert.equal(workflows.length, 0);
  await page.reload();
  await expect(page.getByRole('option', { name: 'Legacy', exact: true })).toHaveCount(0);
});

test('graph canvas fits all nodes at 1440', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockWorkflowFixtures(page);
  await startDraft(page);
  await addOcrNode(page);
  await addLlmNode(page);
  const nodes = page.locator('.graph-node');
  await expect(nodes).toHaveCount(2);
  const outer = await page.locator('.graph-outer').boundingBox();
  assert.ok(outer);
  for (let i = 0; i < 2; i++) {
    const box = await nodes.nth(i).boundingBox();
    assert.ok(box);
    expect(box.y + box.height).toBeLessThanOrEqual(outer.y + outer.height + 1);
    expect(box.x + box.width).toBeLessThanOrEqual(outer.x + outer.width + 1);
    expect(box.y).toBeGreaterThanOrEqual(outer.y - 1);
    expect(box.x).toBeGreaterThanOrEqual(outer.x - 1);
  }
});

test('graph node status does not overlap name', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  await page.route('**/api/v1/workflows/**/probe', async route => {
    const id = workflowIdFromProbeUrl(route.request().url());
    const wf = workflows.find(item => item.id === id);
    const ocr = wf?.nodes.find(node => node.name === 'OCR');
    const llm = wf?.nodes.find(node => node.name === 'Extract');
    await route.fulfill({
      json: {
        workflowId: id,
        nodes: [
          {
            nodeId: ocr?.id ?? 'ocr',
            nodeName: 'OCR',
            kind: 'ocr',
            status: 'completed',
            text: 'OCR text',
            durationMs: 120
          },
          {
            nodeId: llm?.id ?? 'llm',
            nodeName: 'Extract',
            kind: 'llm',
            modelId: 'gpt-4o',
            status: 'incomplete',
            text: '',
            durationMs: 80,
            stopReason: 'max_output_tokens'
          }
        ]
      }
    });
  });
  await saveLinearWorkflow(page);
  await attachFixtureDocument(page);
  await clickRunProbe(page);
  await expect(page.locator('.graph-node .graph-node-status').first()).toBeVisible({ timeout: 15_000 });
  const nodes = page.locator('.graph-node');
  const count = await nodes.count();
  for (let i = 0; i < count; i++) {
    const node = nodes.nth(i);
    const status = node.locator('.graph-node-status');
    if ((await status.count()) === 0) continue;
    const name = node.locator('.graph-node-name');
    const [nBox, sBox] = await Promise.all([name.boundingBox(), status.boundingBox()]);
    assert.ok(nBox && sBox);
    expect(nBox.y + nBox.height).toBeLessThanOrEqual(sBox.y + 1);
  }
});

test('prompt editor does not overlap Connection section', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockWorkflowFixtures(page);
  await startDraft(page);
  await addOcrNode(page);
  await addLlmNode(page);
  const card = editor(page);
  const prompt = card.locator('.wf-prompt');
  await expect(prompt).toBeVisible();
  const conn = card.locator('details.wf-connection summary');
  const [pBox, cBox] = await Promise.all([prompt.boundingBox(), conn.boundingBox()]);
  assert.ok(pBox && cBox);
  expect(pBox.y + pBox.height).toBeLessThanOrEqual(cBox.y + 1);
});

for (const viewport of [
  { width: 1440, height: 900, columns: 3 },
  { width: 1024, height: 800, columns: 2 },
  { width: 375, height: 720, columns: 1 }
]) {
  test(`workbench layout at ${viewport.width}px`, async ({ page }) => {
    await page.setViewportSize(viewport);
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await mockWorkflowFixtures(page);
    await startDraft(page);
    await addOcrNode(page);
    await addLlmNode(page);
    const workbench = page.locator('.wf-workbench');
    await expect(workbench).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1)).toBe(true);
    if (viewport.width >= 1100) {
      await expect(page.getByRole('heading', { name: 'Probe', exact: true })).toBeVisible();
    }
    if (viewport.width <= 375) {
      await expect(page.getByRole('button', { name: 'Run', exact: true })).toBeVisible();
    }
  });
}

test('JSON tree null jump unfolds and highlights', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  await page.route('**/api/v1/workflows/**/probe', async route => {
    const id = workflowIdFromProbeUrl(route.request().url());
    const wf = workflows.find(item => item.id === id);
    const llm = wf?.nodes.find(node => node.name === 'Extract');
    const ocr = wf?.nodes.find(node => node.name === 'OCR');
    await route.fulfill({
      json: {
        workflowId: id,
        nodes: [
          {
            nodeId: ocr?.id ?? 'o',
            nodeName: 'OCR',
            kind: 'ocr',
            status: 'completed',
            text: 'ocr',
            durationMs: 1
          },
          {
            nodeId: llm?.id ?? 'l',
            nodeName: 'Extract',
            kind: 'llm',
            status: 'completed',
            text: JSON_PROBE_TEXT,
            promptVersion: 1,
            durationMs: 2,
            usage: { inputTokens: 10, outputTokens: 5, totalTokens: 15 }
          }
        ]
      }
    });
  });
  await saveLinearWorkflow(page);
  await attachFixtureDocument(page);
  await clickRunProbe(page);
  await waitProbeFinished(page);
  await selectDagNode(page, 'Extract');
  await expect(page.getByText('Parses as JSON')).toBeVisible();
  await expect(page.getByRole('button', { name: /2 null/ })).toBeVisible();
  const jump = page.locator('.wf-null-jump');
  await jump.evaluate((el: HTMLElement) => el.click());
  await expect(page.locator('.jsonline.is-active')).toHaveCount(1);
  await jump.evaluate((el: HTMLElement) => el.click());
  await expect(jump).toHaveAttribute('aria-label', /line 6/);
});

test('Text view shows verbatim JSON number formatting', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  await page.route('**/api/v1/workflows/**/probe', async route => {
    const id = workflowIdFromProbeUrl(route.request().url());
    const llm = workflows.find(item => item.id === id)?.nodes.find(node => node.name === 'Extract');
    await route.fulfill({
      json: {
        workflowId: id,
        nodes: [
          {
            nodeId: llm?.id ?? 'l',
            nodeName: 'Extract',
            kind: 'llm',
            status: 'completed',
            text: JSON_PROBE_TEXT,
            durationMs: 1
          }
        ]
      }
    });
  });
  await saveLinearWorkflow(page);
  await attachFixtureDocument(page);
  await clickRunProbe(page);
  await waitProbeFinished(page);
  await selectDagNode(page, 'Extract');
  await expect(page.locator('.jsonline').filter({ hasText: '6200' }).first()).toBeVisible();
  const outputView = page.getByRole('group', { name: 'Output view' });
  const probePanel = page.locator('#wf-probe-panel');
  const [outBox, probeBox] = await Promise.all([outputView.boundingBox(), probePanel.boundingBox()]);
  assert.ok(outBox && probeBox);
  const overlaps =
    outBox.x < probeBox.x + probeBox.width &&
    outBox.x + outBox.width > probeBox.x &&
    outBox.y < probeBox.y + probeBox.height &&
    outBox.y + outBox.height > probeBox.y;
  expect(overlaps).toBe(false);
  await outputView.getByRole('radio', { name: 'Text' }).click();
  await expect(page.locator('pre.wf-raw')).toContainText('6200.00', { timeout: 5000 });
});

test('fenced JSON is not parsed as JSON', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  await page.route('**/api/v1/workflows/**/probe', async route => {
    const id = workflowIdFromProbeUrl(route.request().url());
    const llm = workflows.find(item => item.id === id)?.nodes.find(node => node.name === 'Extract');
    await route.fulfill({
      json: {
        workflowId: id,
        nodes: [
          {
            nodeId: llm?.id ?? 'l',
            nodeName: 'Extract',
            kind: 'llm',
            status: 'completed',
            text: '```json\n{"a":1}\n```',
            durationMs: 1
          }
        ]
      }
    });
  });
  await saveLinearWorkflow(page);
  await attachFixtureDocument(page);
  await clickRunProbe(page);
  await waitProbeFinished(page);
  await selectDagNode(page, 'Extract');
  const pill = page.getByText('Text, not JSON');
  await expect(pill).toBeVisible();
  await expect(pill).toHaveAttribute('title', /code fence/i);
});

test('edits keep probe results with stale marker', async ({ page }) => {
  await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page);
  await attachFixtureDocument(page);
  await clickRunProbe(page);
  await page.locator('.graph-node').filter({ hasText: 'OCR' }).click();
  await expect(page.getByText('Known OCR text')).toBeVisible();
  await page.getByRole('textbox', { name: 'Workflow name' }).fill('Invoices edited');
  await expect(page.getByText('Workflow changed since this Probe')).toBeVisible();
  await expect(page.getByText('Known OCR text')).toBeVisible();
});

test('save and run persists workflow then probes', async ({ page }) => {
  const { writes } = await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page);
  await attachFixtureDocument(page);
  await page.getByRole('textbox', { name: 'Workflow name' }).fill('Invoices edited');
  await ensureProbePanelOpen(page);
  await page.getByRole('button', { name: 'Save and run', exact: true }).click();
  await waitProbeFinished(page);
  await selectDagNode(page, 'OCR');
  await expect(page.getByText('Known OCR text')).toBeVisible();
  const putIndex = writes.findIndex(entry => entry.method === 'PUT' && entry.path === '/api/v1/workflows/w1');
  const probeIndex = writes.findIndex(entry => entry.method === 'POST' && entry.path === '/api/v1/workflows/w1/probe');
  assert.ok(putIndex >= 0 && probeIndex >= 0);
  assert.ok(putIndex < probeIndex);
});

test('save and run appends prompt version before probe', async ({ page }) => {
  const { writes } = await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page);
  await attachFixtureDocument(page);
  await page.getByRole('textbox', { name: 'Prompt content' }).fill('body\n  ');
  await ensureProbePanelOpen(page);
  await page.getByRole('button', { name: 'Save and run', exact: true }).click();
  await expect
    .poll(() => writes.some(entry => entry.method === 'POST' && entry.path.endsWith('/probe')), { timeout: 10_000 })
    .toBe(true);
  const versionIndex = writes.findIndex(entry => entry.method === 'POST' && entry.path === '/api/v1/prompts/p1/versions');
  const probeIndex = writes.findIndex(entry => entry.method === 'POST' && entry.path.endsWith('/probe'));
  assert.ok(versionIndex >= 0 && probeIndex >= 0);
  assert.ok(versionIndex < probeIndex);
  const versionBody = writes[versionIndex]?.body as { content: string };
  assert.equal(versionBody.content, 'body\n  ');
});

test('Control+Enter runs probe from prompt textarea', async ({ page }) => {
  const { writes } = await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page);
  await attachFixtureDocument(page);
  await page.locator('.wf-prompt').focus();
  await page.keyboard.press('Control+Enter');
  await expect.poll(() => writes.some(entry => entry.method === 'POST' && entry.path.endsWith('/probe'))).toBe(true);
});

test('usage and pricing show estimated cost', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page);
  await attachFixtureDocument(page);
  await page.getByRole('spinbutton', { name: 'Input' }).fill('1.25');
  await page.getByRole('spinbutton', { name: 'Output' }).fill('10');
  await page.getByRole('spinbutton', { name: 'Output' }).blur();
  await clickRunProbe(page);
  await waitProbeFinished(page);
  await selectDagNode(page, 'Extract');
  await expect(page.getByText('Est.', { exact: false })).toBeVisible();
});

test('probe panel knob at 1440 and compact run when closed', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page);
  const hide = page.getByRole('button', { name: 'Hide Probe panel' });
  await expect(hide).toHaveAttribute('aria-expanded', 'true');
  await hide.click();
  await expect(page.getByRole('button', { name: 'Show Probe panel' })).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByRole('button', { name: 'Run', exact: true })).toBeVisible();
});

test('probe panel starts closed at 1024', async ({ page }) => {
  await page.setViewportSize({ width: 1024, height: 800 });
  await mockWorkflowFixtures(page);
  await startDraft(page);
  await expect(page.getByRole('button', { name: 'Show Probe panel' })).toBeVisible();
});

test('stop aborts an in-flight probe', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page);
  await attachFixtureDocument(page);
  await ensureProbePanelOpen(page);
  let release!: () => void;
  const gate = new Promise<void>(resolve => {
    release = resolve;
  });
  await page.route('**/api/v1/workflows/**/probe', async route => {
    await gate;
    await route.fulfill({ json: { workflowId: 'w1', nodes: defaultProbeNodes([]) } });
  });
  await clickRunProbe(page);
  await expect(page.getByRole('button', { name: /^Stop:/ })).toBeEnabled({ timeout: 5000 });
  await page.getByRole('button', { name: /^Stop:/ }).click();
  release();
  await expect(page.getByText(/Probe stopped/i)).toBeVisible();
});