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

const prompts = [
  {
    id: 'p1',
    name: 'Extract',
    createdAt: CREATED,
    latestVersion: { id: 'v1', version: 1, content: 'body', createdAt: CREATED }
  }
];

const linked = (entry: Workflow) => ({ ...entry, graphId: 'g1', graphName: 'Invoice extraction' });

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
  const wf = workflows.find((item) => item.id === id);
  if (path.endsWith('/probe')) {
    assert.equal(request.headers()['goldfin-node-outputs'], 'true');
    record(request);
    await route.fulfill({
      json: { workflowId: id, saved: true, nodes: defaultProbeNodes(wf?.nodes ?? []) }
    });
    return;
  }
  const method = request.method();
  if (method === 'GET') {
    if (!wf) await workflowNotFound(route);
    else await route.fulfill({ json: linked(wf) });
    return;
  }
  if (!wf) {
    await workflowNotFound(route);
    return;
  }
  if (method === 'PATCH') {
    Object.assign(wf, record(request));
    await route.fulfill({ json: linked(wf) });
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
  return nodes.map((node) => {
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

function linearWorkflowNodes(): WfNode[] {
  return [
    { id: 'n1', name: 'OCR', connectorId: 'ocr', inputNodeIds: [] },
    {
      id: 'n2',
      name: 'Extract',
      connectorId: 'llm',
      modelId: 'gpt-4o',
      promptId: 'p1',
      inputNodeIds: ['n1']
    }
  ];
}

async function openSeededWorkflow(
  page: Page,
  workflows: Workflow[],
  nodes: WfNode[] = linearWorkflowNodes()
) {
  workflows.push({
    id: 'w1',
    name: 'Invoices',
    nodes,
    createdAt: CREATED,
    updatedAt: CREATED
  });
  await page.goto('/workflows/editor/?id=w1');
  await expect(page.locator('.wf-saved')).toContainText('Invoices');
}

async function saveLinearWorkflow(page: Page, workflows: Workflow[]) {
  await openSeededWorkflow(page, workflows);
}

async function attachFixtureDocument(page: Page) {
  await page.getByLabel('Document', { exact: true }).setInputFiles({
    name: 'invoice.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('%PDF-1.4')
  });
}

/** Mocks a Probe run; reading the saved Probe falls through to the fixture's `{ probe: null }`. */
async function routeProbeRun(page: Page, handler: (route: Route) => unknown) {
  await page.route('**/api/v1/saved-workflows/**/probe', async (route) => {
    if (route.request().method() !== 'POST') return route.fallback();
    await handler(route);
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

  await page.route('**/api/v1/connectors', async (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { connectors } });
    return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
  });
  await page.route('**/api/v1/prompts', async (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { prompts } });
    return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
  });
  await page.route('**/api/v1/prompts/*/versions', async (route) => {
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

  await page.route('**/api/v1/workflows', (route) =>
    route.fulfill({
      json: {
        workflows: [
          {
            id: 'g1',
            name: 'Invoice extraction',
            createdAt: CREATED,
            updatedAt: CREATED,
            nodes: linearWorkflowNodes()
          }
        ]
      }
    })
  );
  await page.route('**/api/v1/saved-workflows', async (route) => {
    const request = route.request();
    if (request.method() === 'GET')
      return route.fulfill({ json: { workflows: workflows.map(linked) } });
    if (request.method() === 'POST') {
      const body = record(request) as { name: string; graphId: string };
      const wf: Workflow = {
        id: `w${workflows.length + 1}`,
        name: body.name,
        nodes: linearWorkflowNodes(),
        createdAt: CREATED,
        updatedAt: CREATED
      };
      workflows.push(wf);
      return route.fulfill({ status: 201, json: linked(wf) });
    }
    return route.fulfill({ status: 405, json: { message: 'Method not allowed.' } });
  });

  await page.route('**/api/v1/saved-workflows/**', (route) =>
    fulfillWorkflowItemRoute(route, workflows, record)
  );
  await page.route('**/api/v1/saved-workflows/**/probe', (route) =>
    route.request().method() === 'GET' ? route.fulfill({ json: { probe: null } }) : route.fallback()
  );

  return { workflows, writes };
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
  await ensureProbePanelOpen(page);
  await page.getByRole('button', { name: 'Run Probe', exact: true }).click();
}

async function openDrawer(page: Page) {
  await page.getByRole('button', { name: /^Nodes /, expanded: false }).click();
}

async function viewNodeStatus(page: Page, node: Locator) {
  await node.click({ button: 'right' });
  await page.getByRole('menuitem', { name: 'View status' }).click();
  return page.getByRole('dialog', { name: 'Execution status' });
}

async function selectDagNode(page: Page, name: string) {
  await openDrawer(page);
  await page.locator('button.graph-node').filter({ hasText: name }).first().click();
}

function workflowIdFromProbeUrl(url: string): string {
  return new URL(url).pathname.split('/').filter(Boolean)[3] ?? 'w1';
}

test('runs a Workflow Probe and renders node outputs', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page, workflows);
  await page.getByLabel('Document', { exact: true }).setInputFiles({
    name: 'invoice.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('%PDF-1.4')
  });
  await clickRunProbe(page);
  await openDrawer(page);
  await page.locator('.graph-node').filter({ hasText: 'OCR' }).click();
  await expect(page.getByText('Known OCR text')).toBeVisible({ timeout: 15_000 });
  await page.locator('.graph-node').filter({ hasText: 'Extract' }).click();
  await expect(page.getByText('Parsed LLM text')).toBeVisible();
  await expect(
    page.getByRole('region', { name: 'Result column' }).getByText('Prompt v1', { exact: true })
  ).toBeVisible();
  await page.locator('button.graph-node').last().click({ button: 'right' });
  expect((await page.getByRole('menu').boundingBox())!.width).toBeLessThan(150);
  await page.getByRole('menuitem', { name: 'View status' }).click();
  await expect(page.getByRole('dialog')).toContainText('Success');
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: 'Timeline' }).click();
  const timing = page.getByRole('group', { name: 'Node execution timeline' });
  await expect(timing.locator('.row')).toHaveCount(2);
  const bars = await timing
    .locator('.bar')
    .evaluateAll((elements) => elements.map((el) => el.getBoundingClientRect()));
  expect(bars[1]!.left).toBeCloseTo(bars[0]!.right, 0);
  expect(bars[1]!.width).toBeCloseTo(bars[0]!.width * 2, 0);
  await timing.locator('.row').first().click();
  await page.getByRole('button', { name: 'Graph', exact: true }).click();
  await expect(page.locator('.graph-node').first()).toBeVisible();
  await expect(page.getByText('Known OCR text')).toBeVisible();
});

test('timeline replays locally, pauses and shows node usage on focus', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  await page.addInitScript(() => {
    localStorage.setItem(
      'goldfin.modelPricing.v1',
      JSON.stringify({
        'llm:gpt-4o': { input: 1.25, output: 10 }
      })
    );
  });
  let calls = 0;
  await routeProbeRun(page, async (route) => {
    calls++;
    const nodes = defaultProbeNodes(linearWorkflowNodes()).map((node) => ({
      ...node,
      durationMs: 5000
    }));
    await route.fulfill({ json: { workflowId: 'w1', saved: true, nodes } });
  });
  await saveLinearWorkflow(page, workflows);
  await attachFixtureDocument(page);
  await clickRunProbe(page);
  await page.getByRole('button', { name: 'Timeline' }).click();
  const timeline = page.getByRole('group', { name: 'Node execution timeline' });
  await expect(timeline.locator('.cursor')).toHaveText('10s');
  const extract = timeline.getByRole('button', { name: /^Extract,/ });
  await expect(extract).toHaveAccessibleDescription(/gpt-4o.*1,753 tokens.*Est\. \$0\.0050/);
  await extract.focus();
  await expect(timeline.getByRole('tooltip')).toContainText('1,753 tokens');
  await page.keyboard.press('Escape');
  await expect(timeline.getByRole('tooltip')).toHaveCount(0);
  await timeline.getByText('2x', { exact: true }).click();
  await timeline.getByRole('button', { name: 'Replay timeline' }).click();
  await timeline.getByRole('button', { name: 'Pause timeline' }).click();
  await expect(timeline.locator('.cursor')).not.toHaveText('10s');
  await timeline.getByRole('button', { name: 'Resume timeline' }).click();
  await expect(timeline.getByRole('button', { name: 'Pause timeline' })).toBeVisible();
  expect(calls).toBe(1);
});

test('shows stopReason on an incomplete LLM node', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  await routeProbeRun(page, async (route) => {
    const path = new URL(route.request().url()).pathname;
    const id = path.split('/').filter(Boolean)[3] ?? 'w1';
    const wf = workflows.find((item) => item.id === id);
    const ocr = wf?.nodes.find((node) => node.name === 'OCR');
    const extract = wf?.nodes.find((node) => node.name === 'Extract');
    await route.fulfill({
      json: {
        workflowId: id,
        saved: true,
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
  await saveLinearWorkflow(page, workflows);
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
  await openDrawer(page);
  const drawer = await viewNodeStatus(page, page.getByRole('button', { name: /Extract, LLM/ }));
  await expect(drawer).toContainText('Output token limit');
  await expect(drawer.locator('pre')).toHaveText('partial');
});

test('shows fail-fast error output without fabricated text', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  await routeProbeRun(page, async (route) => {
    const path = new URL(route.request().url()).pathname;
    const id = path.split('/').filter(Boolean)[3] ?? 'w1';
    const wf = workflows.find((item) => item.id === id);
    const ocr = wf?.nodes.find((node) => node.name === 'OCR');
    await route.fulfill({
      json: {
        workflowId: id,
        saved: true,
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
  await openSeededWorkflow(page, workflows);
  await page.getByLabel('Document', { exact: true }).setInputFiles({
    name: 'invoice.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('%PDF-1.4')
  });
  await clickRunProbe(page);
  await page.getByRole('button', { name: 'Select failed node' }).click();
  await expect(page.getByRole('alert').getByLabel('Error details')).toHaveValue('OCR failed.');
  await expect(page.getByText('Parsed LLM text')).toHaveCount(0);
  await openDrawer(page);
  const status = await viewNodeStatus(page, page.locator('button.graph-node').first());
  await expect(status.getByLabel('Error details')).toHaveValue('OCR failed.');
  await expect(status).toContainText('Failed');
  await page.keyboard.press('Escape');
  await expect(status).toBeHidden();
  const skipped = await viewNodeStatus(
    page,
    page.getByRole('button', { name: /Extract, LLM node.*Not reached/ })
  );
  await expect(skipped).toContainText('Not reached. The Probe stopped at OCR.');
});

test('Workflows opens the folder library and waits for a selection', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  workflows.push({
    id: 'w-old',
    name: 'Older',
    nodes: linearWorkflowNodes(),
    createdAt: '2025-01-01T00:00:00Z',
    updatedAt: '2025-01-01T00:00:00Z'
  });
  workflows.push({
    id: 'w-new',
    name: 'Newer',
    nodes: linearWorkflowNodes(),
    createdAt: CREATED,
    updatedAt: '2026-06-01T00:00:00Z'
  });
  await page.goto('/workflows/');
  await expect(page.getByRole('link', { name: 'Older' })).toBeVisible();
  await page.getByRole('link', { name: 'Newer' }).click();
  await expect(page).toHaveURL(/editor\/\?id=w-new/);
  await expect(page.locator('.wf-saved')).toContainText('Newer');
});

test('a missing Workflow never opens another Workflow', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  await openSeededWorkflow(page, workflows);
  await page.goto('/workflows/editor/?id=missing');
  await expect(page.getByRole('alert')).toHaveText('Workflow not found.');
  await expect(page.locator('.wf-saved')).toHaveCount(0);
});

test('graph canvas fits all nodes at 1440', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { workflows } = await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page, workflows);
  await openDrawer(page);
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
  await routeProbeRun(page, async (route) => {
    const id = workflowIdFromProbeUrl(route.request().url());
    const wf = workflows.find((item) => item.id === id);
    const ocr = wf?.nodes.find((node) => node.name === 'OCR');
    const llm = wf?.nodes.find((node) => node.name === 'Extract');
    await route.fulfill({
      json: {
        workflowId: id,
        saved: true,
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
  await saveLinearWorkflow(page, workflows);
  await attachFixtureDocument(page);
  await clickRunProbe(page);
  await openDrawer(page);
  await expect(page.locator('.graph-node .graph-node-status').first()).toBeVisible({
    timeout: 15_000
  });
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

for (const viewport of [
  { width: 1440, height: 900, columns: 3 },
  { width: 1024, height: 800, columns: 2 },
  { width: 375, height: 720, columns: 1 }
]) {
  test(`workbench layout at ${viewport.width}px`, async ({ page }) => {
    await page.setViewportSize(viewport);
    await page.emulateMedia({ reducedMotion: 'reduce' });
    const { workflows } = await mockWorkflowFixtures(page);
    await saveLinearWorkflow(page, workflows);
    const workbench = page.locator('.wf-workbench');
    await expect(workbench).toBeVisible();
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1)
    ).toBe(true);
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
  await routeProbeRun(page, async (route) => {
    const id = workflowIdFromProbeUrl(route.request().url());
    const wf = workflows.find((item) => item.id === id);
    const llm = wf?.nodes.find((node) => node.name === 'Extract');
    const ocr = wf?.nodes.find((node) => node.name === 'OCR');
    await route.fulfill({
      json: {
        workflowId: id,
        saved: true,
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
  await saveLinearWorkflow(page, workflows);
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
  await page.setViewportSize({ width: 1440, height: 900 });
  const { workflows } = await mockWorkflowFixtures(page);
  await routeProbeRun(page, async (route) => {
    const id = workflowIdFromProbeUrl(route.request().url());
    const llm = workflows
      .find((item) => item.id === id)
      ?.nodes.find((node) => node.name === 'Extract');
    await route.fulfill({
      json: {
        workflowId: id,
        saved: true,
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
  await saveLinearWorkflow(page, workflows);
  await attachFixtureDocument(page);
  await clickRunProbe(page);
  await waitProbeFinished(page);
  await selectDagNode(page, 'Extract');
  await expect(page.locator('.jsonline').filter({ hasText: '6200' }).first()).toBeVisible();
  await page
    .getByRole('group', { name: 'Output view' })
    .getByRole('radio', { name: 'Text' })
    .click();
  await expect(page.locator('pre.wf-raw')).toContainText('6200.00', { timeout: 5000 });
});

test('fenced JSON is not parsed as JSON', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  await routeProbeRun(page, async (route) => {
    const id = workflowIdFromProbeUrl(route.request().url());
    const llm = workflows
      .find((item) => item.id === id)
      ?.nodes.find((node) => node.name === 'Extract');
    await route.fulfill({
      json: {
        workflowId: id,
        saved: true,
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
  await saveLinearWorkflow(page, workflows);
  await attachFixtureDocument(page);
  await clickRunProbe(page);
  await waitProbeFinished(page);
  await selectDagNode(page, 'Extract');
  const pill = page.getByText('Text, not JSON');
  await expect(pill).toBeVisible();
  await expect(pill).toHaveAttribute('title', /code fence/i);
});

test('usage and pricing show estimated cost', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { workflows } = await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page, workflows);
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
  const { workflows } = await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page, workflows);
  const hide = page.getByRole('button', { name: 'Hide Probe panel' });
  await expect(hide).toHaveAttribute('aria-expanded', 'true');
  await hide.click();
  await expect(page.getByRole('button', { name: 'Show Probe panel' })).toHaveAttribute(
    'aria-expanded',
    'false'
  );
  await expect(page.getByRole('button', { name: 'Run', exact: true })).toBeVisible();
});

for (const width of [1440, 375]) {
  test(
    'Probe rail stays centered and keyboard toggles are immediate at ' + width,
    async ({ page }) => {
      await page.setViewportSize({ width, height: 820 });
      const { workflows } = await mockWorkflowFixtures(page);
      await saveLinearWorkflow(page, workflows);
      const panel = page.locator('#wf-probe-panel');
      const knob = page.locator('.wf-knob');
      const area = (await page.locator('.wf-workbench').boundingBox())!;
      const result = page.getByLabel('Result column');
      if (width === 375) await knob.press('Enter');
      await knob.click();
      await expect(knob).toHaveAttribute('aria-expanded', 'false');
      await expect(panel).toHaveAttribute('inert', '');
      await expect(panel).toBeHidden();
      const box = (await knob.boundingBox())!;
      expect(box.x + box.width / 2 - area.x).toBeCloseTo(10);
      expect(box.y + box.height / 2 - area.y).toBeCloseTo(area.height / 2);
      expect((await result.boundingBox())!.x - area.x).toBeCloseTo(20);
      await knob.press('Enter');
      await expect(knob).toHaveAttribute('aria-expanded', 'true');
      expect(await panel.evaluate((el) => el.getAnimations().length)).toBe(0);
      const open = (await panel.boundingBox())!;
      expect(open.width).toBe(300);
      expect(open.x).toBeCloseTo(area.x);
      await page.emulateMedia({ reducedMotion: 'reduce' });
      await knob.click();
      expect(await panel.evaluate((el) => el.getAnimations().length)).toBe(0);
      await expect(panel).toBeHidden();
    }
  );
}

test('probe panel starts closed at 1024', async ({ page }) => {
  await page.setViewportSize({ width: 1024, height: 800 });
  const { workflows } = await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page, workflows);
  await expect(page.getByRole('button', { name: 'Show Probe panel' })).toBeVisible();
});

test('stop aborts an in-flight probe', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { workflows } = await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page, workflows);
  await attachFixtureDocument(page);
  await ensureProbePanelOpen(page);
  let release!: () => void;
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  await routeProbeRun(page, async (route) => {
    await gate;
    await route.fulfill({ json: { workflowId: 'w1', saved: true, nodes: defaultProbeNodes([]) } });
  });
  await clickRunProbe(page);
  await expect(page.getByRole('button', { name: /^Stop:/ })).toBeEnabled({ timeout: 5000 });
  const signal = page.locator('.probe-signal i');
  await expect(signal).toHaveCount(4);
  await expect(page.locator('.probe-running')).toContainText('Running Probe');
  expect(
    await signal.evaluateAll(
      (bars) => new Set(bars.map((bar) => getComputedStyle(bar).animationDelay)).size
    )
  ).toBe(4);
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await expect(signal.first()).toHaveCSS('animation-name', 'none');
  await expect(page.locator('.probe-running')).toBeEnabled();
  await page.getByRole('button', { name: /^Stop:/ }).click();
  release();
  await expect(page.getByText(/Probe stopped/i)).toBeVisible();
});
test('shows only active Displays, ordered by number even when the selected node changes', async ({
  page
}) => {
  const { workflows } = await mockWorkflowFixtures(page);
  const displays = [10, 1, 2].map((displayId) => ({
    displayId,
    id: 'd' + displayId,
    operation: 'display',
    inactive: displayId === 1,
    connectorId: '',
    inputNodeIds: ['n2'],
    name: 'Result ' + displayId
  }));
  await openSeededWorkflow(page, workflows, [...linearWorkflowNodes(), ...displays]);
  await attachFixtureDocument(page);
  await clickRunProbe(page);
  const results = page.getByLabel('Result column');
  await expect(results.locator('article h3')).toHaveText(['#2 · Result 2', '#10 · Result 10']);
  await openDrawer(page);
  await page.locator('button.graph-node').filter({ hasText: 'OCR' }).click();
  await expect(results.locator('pre')).toHaveText(['Parsed LLM text', 'Parsed LLM text']);
  await expect(results).not.toContainText('Known OCR text');
  await expect(results.getByRole('switch', { name: 'Node outputs' })).toHaveCount(0);
  const drawer = await viewNodeStatus(
    page,
    page.locator('button.graph-node').filter({ hasText: 'OCR' })
  );
  await expect(drawer.locator('pre')).toHaveText('Known OCR text');
  await drawer.getByRole('button', { name: 'Close' }).click();
  await expect(drawer).toBeHidden();
  await expect(results.locator('article h3')).toHaveText(['#2 · Result 2', '#10 · Result 10']);
});

async function runDisplays(page: Page, text: string, stopReason?: string) {
  const { workflows } = await mockWorkflowFixtures(page);
  const displays = [1, 2].map((displayId) => ({
    id: 'd' + displayId,
    name: 'Result ' + displayId,
    operation: 'display',
    displayId,
    connectorId: '',
    inputNodeIds: ['n2']
  }));
  await routeProbeRun(page, (route) =>
    route.fulfill({
      json: {
        workflowId: 'w1',
        saved: true,
        nodes: displays.map(({ id, name }) => ({
          nodeId: id,
          nodeName: name,
          kind: 'display',
          status: stopReason ? 'incomplete' : 'completed',
          stopReason,
          text,
          durationMs: 0
        }))
      }
    })
  );
  await openSeededWorkflow(page, workflows, [...linearWorkflowNodes(), ...displays]);
  await attachFixtureDocument(page);
  await clickRunProbe(page);
  return page.getByLabel('Result column').getByRole('article');
}

test('each Display switches between Formatted, JSON and verbatim Text independently', async ({
  page
}) => {
  const results = await runDisplays(page, JSON_PROBE_TEXT);
  const first = results.first();
  const output = first.getByRole('region', { name: 'Result 1 output' });
  await expect(output.getByLabel('Missing value')).toHaveCount(2);
  await expect(output).toContainText('items: [ 2 items');
  await expect(output).toContainText('1: null');
  await first.getByRole('button', { name: 'Collapse all' }).click();
  await expect(output.getByLabel('Missing value')).toHaveCount(1);
  const jump = first.getByRole('button', { name: /2 missing/ });
  await jump.press('Enter');
  await jump.press('Enter');
  await expect(output.getByLabel('Missing value')).toHaveCount(2);
  await expect(jump).toContainText('2/2');
  await output.getByRole('button', { name: /items:/ }).press('Enter');
  await first.getByRole('radio', { name: 'JSON' }).click();
  await expect(output).toContainText('"gap": null,');
  await expect(output.getByLabel('Missing value')).toHaveCount(2);
  await expect(output.getByRole('button')).toHaveCount(0);
  await first.getByRole('radio', { name: 'Text' }).click();
  await expect(first.locator('pre')).toHaveText(JSON_PROBE_TEXT);
  await expect(results.last().getByRole('radio', { name: 'Formatted' })).toBeChecked();
  await expect(results.last().getByLabel('Missing value')).toHaveCount(2);
});

test('cut-off Displays keep the stop reason and original text inside a scrollable window', async ({
  page
}) => {
  const source = '[\n' + '  10.00,\n'.repeat(100) + '  10.00\n]';
  const first = (await runDisplays(page, source, 'length')).first();
  await expect(first).toContainText('Stopped · Output token limit');
  await expect(first.getByRole('radio')).toHaveCount(0);
  const output = first.getByRole('region', { name: 'Result 1 output' });
  await expect(output).toHaveJSProperty('textContent', source);
  expect(await output.evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(true);
});

test('a Display view fits its content, stays inside the Result column and resizes by its bar', async ({
  page
}) => {
  await page.setViewportSize({ width: 1440, height: 1400 });
  const rows = Array.from({ length: 30 }, (_, i) => `"field${i}": ${i}`).join(',');
  const first = (await runDisplays(page, `{${rows}}`)).first();
  const output = first.getByRole('region', { name: 'Result 1 output' });
  const column = page.getByLabel('Result column');
  const height = async () => (await output.boundingBox())!.height;
  const full = await height();
  expect(full).toBeGreaterThan(600);
  expect(await output.evaluate((el) => el.scrollHeight - el.clientHeight)).toBeLessThanOrEqual(1);

  const grip = first.getByRole('button', { name: 'Resize Result 1 output' });
  await grip.focus();
  await page.keyboard.press('ArrowUp');
  expect(await height()).toBeCloseTo(full - 48, 0);
  await grip.dblclick();
  expect(await height()).toBeCloseTo(full, 0);

  const bar = (await grip.boundingBox())!;
  await page.mouse.move(bar.x + bar.width / 2, bar.y + 5);
  await page.mouse.down();
  await page.mouse.move(bar.x + bar.width / 2, bar.y - 195, { steps: 5 });
  await page.mouse.up();
  expect(await height()).toBeCloseTo(full - 200, 0);

  await grip.dblclick();
  const drawer = page.getByRole('button', { name: /^Nodes/ });
  await drawer.focus();
  for (let i = 0; i < 12; i++) await page.keyboard.press('ArrowUp');
  const squeezed = (await output.boundingBox())!;
  const area = (await column.boundingBox())!;
  expect(squeezed.height).toBeLessThan(full);
  expect(squeezed.y + squeezed.height).toBeLessThanOrEqual(area.y + area.height);
});

test('What runs handles worst case data and missing model details', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 860 });
  const { workflows } = await mockWorkflowFixtures(page);
  const [ocr, llm] = linearWorkflowNodes();
  assert.ok(ocr && llm);
  const worst = [
    { ...ocr, name: '財務部門 · 請求書の読み取り 📄' },
    {
      ...llm,
      name: 'InternationalInvoiceExtractionForNorthwindIndustrialSuppliesAndDistributionEurope',
      modelId: 'northwind-production-accounts-payable-invoice-extraction-west-europe-2026-10-21',
      format: 'toon'
    },
    { id: 'c', name: 'T', connectorId: '', operation: 'toon-json', inputNodeIds: [llm.id] },
    {
      id: 'd',
      name: 'Résumé',
      connectorId: '',
      operation: 'display',
      displayId: 1042,
      inactive: true,
      inputNodeIds: ['c']
    }
  ];
  const cases = [
    linearWorkflowNodes(),
    worst,
    [],
    [ocr],
    Array.from({ length: 1000 }, (_, i) => ({ ...ocr, id: String(i), name: 'Invoice ' + i }))
  ];
  workflows.push(
    ...cases.map((nodes, i) => ({
      id: 'case' + i,
      name: ['Demo data', 'Worst case', 'Empty', 'One', '1000 rows'][i]!,
      nodes,
      createdAt: CREATED,
      updatedAt: CREATED
    }))
  );
  const group = page.getByLabel('Probe panel').locator('section.section-group').first();
  for (const [i, nodes] of cases.entries()) {
    await page.goto('/workflows/editor/?id=case' + i);
    await expect(group).toBeVisible();
    if (i === 1) {
      await expect(group).toContainText('TOON → JSON');
      await expect(group).toContainText('#1042 · Inactive');
    }
    await expect(group.locator('.wf-step')).toHaveCount(nodes.length);
    await expect(group).not.toContainText('Unset');
    expect(await group.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
  }
});

test('bottom drawer resizes, stays centered and leaves room for Results', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 850 });
  const { workflows } = await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page, workflows);
  const panel = page.getByLabel('Probe panel', { exact: true });
  const graph = page.getByLabel('Workflow nodes', { exact: true });
  const result = page.getByLabel('Result column');
  const divider = page.getByRole('button', { name: /^Nodes / });
  const centered = async () => {
    await expect
      .poll(() =>
        page.locator('.graph-outer').evaluate((el) => {
          const outer = el.getBoundingClientRect();
          const cards = Array.from(el.querySelectorAll('.graph-node'), (card) =>
            card.getBoundingClientRect()
          );
          const x = Math.min(...cards.map((r) => r.left)) + Math.max(...cards.map((r) => r.right));
          const y = Math.min(...cards.map((r) => r.top)) + Math.max(...cards.map((r) => r.bottom));
          return Math.abs(x - outer.left - outer.right) + Math.abs(y - outer.top - outer.bottom);
        })
      )
      .toBeLessThan(5);
  };
  await expect(divider).toHaveAttribute('aria-expanded', 'false');
  expect((await panel.boundingBox())!.x).toBeLessThan((await result.boundingBox())!.x);
  const mark = (await divider.locator('.wf-grip-mark').boundingBox())!;
  const column = (await result.boundingBox())!;
  expect(Math.abs(mark.x + mark.width / 2 - (column.x + column.width / 2))).toBeLessThan(1);
  const box = (await divider.boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + 20);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width / 2, 30, { steps: 10 });
  await page.mouse.up();
  await expect(divider).toHaveAttribute('aria-expanded', 'true');
  expect((await result.boundingBox())!.height).toBeGreaterThanOrEqual(150);
  await centered();
  const tall = (await graph.boundingBox())!.height;
  await divider.press('ArrowDown');
  await expect.poll(async () => (await graph.boundingBox())!.height).toBe(tall - 48);
  await centered();
  await page.getByRole('button', { name: 'Hide Probe panel' }).click();
  await centered();
  await page.setViewportSize({ width: 375, height: 750 });
  await centered();
  await divider.press('Home');
  await expect(divider).toHaveAttribute('aria-expanded', 'false');
  await divider.press('Enter');
  await centered();
  await page.setViewportSize({ width: 667, height: 320 });
  await centered();
  const grip = (await divider.boundingBox())!;
  await page.mouse.move(grip.x + grip.width / 2, grip.y + 20);
  await page.mouse.down();
  await page.mouse.move(grip.x + grip.width / 2, 319, { steps: 6 });
  await page.mouse.up();
  await expect(page.locator('.graph-outer')).toBeHidden();
});

test('Probe preference survives refresh and overrides the initial viewport default', async ({
  page
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { workflows } = await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page, workflows);
  await page.getByRole('button', { name: 'Hide Probe panel' }).click();
  await page.reload();
  await expect(page.getByRole('button', { name: 'Show Probe panel' })).toBeVisible();
  await page.getByRole('button', { name: 'Show Probe panel' }).click();
  await page.setViewportSize({ width: 1024, height: 800 });
  await page.reload();
  await expect(page.getByRole('button', { name: 'Hide Probe panel' })).toBeVisible();
});

test('drawer pans, zooms and moves nodes without changing the saved graph', async ({ page }) => {
  const { workflows, writes } = await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page, workflows);
  await openDrawer(page);
  const pane = page.locator('.graph-outer');
  const first = pane.locator('.graph-node').first();
  const second = pane.locator('.graph-node').last();
  await expect(second).toBeVisible();
  const drag = async (x: number, y: number, dx: number) => {
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + dx, y, { steps: 10 });
    await page.mouse.up();
  };
  const area = (await pane.boundingBox())!;
  const before = (await first.boundingBox())!;
  await drag(area.x + 70, area.y + 30, 60);
  await expect.poll(async () => (await first.boundingBox())!.x - before.x).toBeCloseTo(60, 0);
  const start = (await first.boundingBox())!;
  const other = (await second.boundingBox())!;
  await drag(start.x + start.width / 2, start.y + start.height / 2, -85);
  // Svelte Flow starts moving after the pointer crosses its drag threshold.
  await expect.poll(async () => start.x - (await first.boundingBox())!.x).toBeGreaterThan(70);
  const moved = (await first.boundingBox())!;
  await first.click();
  await second.click();
  expect((await first.boundingBox())!.x).toBeCloseTo(moved.x, 0);
  expect((await second.boundingBox())!.x).toBeCloseTo(other.x, 0);
  await page.mouse.move(area.x + 100, area.y + 60);
  await page.mouse.wheel(0, -120);
  await expect.poll(async () => (await first.boundingBox())!.width).toBeGreaterThan(start.width);
  await page.getByRole('button', { name: /^Nodes / }).click();
  await openDrawer(page);
  await expect
    .poll(async () => (await second.boundingBox())!.x - (await first.boundingBox())!.x)
    .toBeGreaterThan(60);
  expect(writes).toHaveLength(0);
});

test('TOON failure shows the full parser message in Results and node status', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  const [ocr, llm] = linearWorkflowNodes();
  assert.ok(ocr && llm);
  const nodes = [
    ocr,
    { ...llm, format: 'toon' },
    { id: 'c', name: 'Convert', connectorId: '', operation: 'toon-json', inputNodeIds: [llm.id] },
    {
      id: 'd',
      name: 'Output',
      connectorId: '',
      operation: 'display',
      displayId: 1,
      inputNodeIds: ['c']
    }
  ];
  const error =
    'Could not convert the TOON response to JSON.\nline 24: duplicate sibling key "' +
    'amount'.repeat(80) +
    '"';
  const reply = '```toon\nheader:\n  total: 100\n  total: 200\n```';
  let probes = 0;
  await routeProbeRun(page, (route) => {
    assert.equal(route.request().headers()['goldfin-node-outputs'], 'true');
    probes++;
    return route.fulfill({
      json: {
        workflowId: 'w1',
        saved: true,
        nodes: [
          ...defaultProbeNodes([ocr]),
          {
            nodeId: llm.id,
            nodeName: llm.name,
            kind: 'llm',
            status: 'completed',
            text: reply,
            durationMs: 20
          },
          {
            nodeId: 'c',
            nodeName: 'Convert',
            kind: 'toon-json',
            status: 'failed',
            durationMs: 1,
            error
          }
        ]
      }
    });
  });
  await openSeededWorkflow(page, workflows, nodes);
  await attachFixtureDocument(page);
  await clickRunProbe(page);
  await expect(page.getByLabel('Convert · Error details')).toHaveValue(error);
  await openDrawer(page);
  const extract = page.getByRole('button', { name: /Extract, LLM/ });
  const drawer = await viewNodeStatus(page, extract);
  await expect(drawer.locator('pre')).toHaveJSProperty('textContent', reply);
  await expect(drawer.locator('pre')).toHaveCSS('overscroll-behavior', 'contain');
  await expect(drawer.getByRole('button', { name: 'Copy node output' })).toBeVisible();
  await expect
    .poll(async () => {
      const box = await drawer.boundingBox();
      const viewport = page.viewportSize();
      return (
        box &&
        viewport &&
        box.x > 0 &&
        box.x + box.width === viewport.width &&
        box.height === viewport.height
      );
    })
    .toBe(true);
  await page.keyboard.press('Escape');
  await expect(drawer).toBeHidden();
  await expect(extract).toBeFocused();
  expect(probes).toBe(1);
  const failed = await viewNodeStatus(
    page,
    page.getByRole('button', { name: /Convert, TOON.*Failed/ })
  );
  const details = failed.getByLabel('Error details');
  await expect(details).toHaveValue(error);
  await expect(details).not.toBeEditable();
  expect(
    await details.evaluate(
      (el) => el.scrollHeight > el.clientHeight && el.scrollWidth <= el.clientWidth
    )
  ).toBe(true);
});

test('a Workflow saves only its name and live Node Graph link, then reopens from the library', async ({
  page
}) => {
  const { writes } = await mockWorkflowFixtures(page);
  await page.goto('/workflows/?graph=g1');
  await expect(page.getByText('No workflows yet')).toBeVisible();
  await page.getByRole('button', { name: 'New workflow' }).click();
  await page.getByLabel('Workflow name').fill('Monthly');
  await page.getByLabel('Node Graph', { exact: true }).click();
  await page.getByRole('option', { name: 'Invoice extraction' }).click();
  await page.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(page).toHaveURL(/workflows\/editor\/\?id=w1/);
  await expect(page.locator('.wf-saved')).toHaveText('Monthly');
  await expect(page.getByRole('link', { name: 'Edit in Node Graphs' })).toHaveAttribute(
    'href',
    '/graphs/editor/?id=g1'
  );
  assert.deepEqual(writes, [
    { method: 'POST', path: '/api/v1/saved-workflows', body: { name: 'Monthly', graphId: 'g1' } }
  ]);
  await page.getByRole('main').getByRole('link', { name: 'Workflows', exact: true }).click();
  await expect(page).toHaveURL(/\/workflows\/$/);
  await page.reload();
  await expect(page.getByRole('link', { name: 'Monthly' })).toBeVisible();
  await expect(page.getByText('Invoice extraction')).toBeVisible();
  await page.getByRole('button', { name: 'Edit Monthly' }).click();
  await page.getByLabel('Workflow name').fill('Weekly');
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await page.getByRole('button', { name: 'Delete Weekly' }).click();
  await page.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(page.getByText('No workflows yet')).toBeVisible();
  assert.deepEqual(
    writes.slice(1).map(({ method, path }) => [method, path]),
    [
      ['PATCH', '/api/v1/saved-workflows/w1'],
      ['DELETE', '/api/v1/saved-workflows/w1']
    ]
  );
});

test('a graph edit after opening refreshes the Workflow before sending the Document', async ({
  page
}) => {
  const { workflows, writes } = await mockWorkflowFixtures(page);
  await saveLinearWorkflow(page, workflows);
  workflows[0]!.nodes[1]!.name = 'Updated extraction';
  await attachFixtureDocument(page);
  await clickRunProbe(page);
  await expect(page.getByRole('alert')).toContainText('The linked Node Graph changed');
  await expect(page.locator('.wf-node-name')).toHaveText('Updated extraction');
  expect(writes).toHaveLength(0);
  await clickRunProbe(page);
  await waitProbeFinished(page);
  expect(writes.map(({ path }) => path)).toEqual(['/api/v1/saved-workflows/w1/probe']);
});

test('new Workflow points to Node Graphs when there is nothing to link', async ({ page }) => {
  await mockWorkflowFixtures(page);
  await page.route('**/api/v1/workflows', (route) => route.fulfill({ json: { workflows: [] } }));
  await page.goto('/workflows/');
  await page.getByRole('button', { name: 'New workflow' }).click();
  await expect(page.getByRole('link', { name: 'Create a Node Graph' })).toHaveAttribute(
    'href',
    '/graphs/'
  );
  await expect(page.getByRole('button', { name: 'Create', exact: true })).toBeDisabled();
});

test('File chooses one Document for this Workflow and accepts UTF-8 input', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  const source = {
    id: 'source',
    name: 'Invoice file',
    operation: 'file',
    connectorId: '',
    inputNodeIds: []
  };
  const extract = { ...linearWorkflowNodes()[1]!, inputNodeIds: [source.id] };
  await openSeededWorkflow(page, workflows, [source, extract]);
  await ensureProbePanelOpen(page);
  const input = page.getByLabel('Invoice file', { exact: true });
  await expect(input).toHaveAttribute('accept', '');
  await expect(page.getByLabel('Document', { exact: true })).toHaveCount(0);
  await expect(page.getByLabel('Probe panel', { exact: true })).not.toContainText(
    'Missing Connector'
  );
  await openDrawer(page);
  const chooser = page.waitForEvent('filechooser');
  await page.locator('button.graph-node').filter({ hasText: 'Invoice file' }).click();
  await (
    await chooser
  ).setFiles({ name: 'invoice.txt', mimeType: 'text/plain', buffer: Buffer.from('Amount 8') });
  await expect(
    page.getByLabel('Probe panel', { exact: true }).getByText('invoice.txt', { exact: true })
  ).toBeVisible();
  await routeProbeRun(page, async (route) => {
    const body = route.request().postDataBuffer()?.toString();
    expect(body?.match(/name="document"/g)).toHaveLength(1);
    expect(body).toContain('Amount 8');
    await route.fulfill({
      json: {
        workflowId: 'w1',
        saved: true,
        nodes: [
          {
            nodeId: source.id,
            nodeName: source.name,
            kind: 'file',
            status: 'completed',
            durationMs: 0
          },
          ...defaultProbeNodes([extract])
        ]
      }
    });
  });
  await clickRunProbe(page);
  await waitProbeFinished(page);
  await expect(page.getByText('Parsed LLM text')).toBeVisible();
  await input.setInputFiles({
    name: 'empty.bin',
    mimeType: 'application/octet-stream',
    buffer: Buffer.alloc(0)
  });
  await expect(page.getByRole('alert')).toContainText('empty');
  await expect(page.getByText('Parsed LLM text')).toHaveCount(0);
  await page.reload();
  await expect(page.getByText('Choose a file', { exact: true }).first()).toBeVisible();
  await expect(page.getByText('empty.bin')).toHaveCount(0);
});

const STALE = /Workflow changed since this Probe/;

for (const { change, promptVersion, removed } of [
  { change: 'a node that ran has left the Node Graph', promptVersion: 1, removed: true },
  { change: 'a node that ran has a newer Prompt version', promptVersion: 2, removed: false }
]) {
  test(`marks a restored Probe stale when ${change}`, async ({ page }) => {
    const errors: Error[] = [];
    page.on('pageerror', (error) => errors.push(error));
    const { workflows } = await mockWorkflowFixtures(page);
    const [ocr, extract] = linearWorkflowNodes();
    const check = { ...extract!, id: 'n3', name: 'Check', inputNodeIds: ['n2'] };
    const graphNodes = removed ? [ocr!, extract!, check] : [ocr!, extract!];
    const results = defaultProbeNodes(graphNodes).map((node) =>
      node.kind === 'llm' ? { ...node, promptVersion, text: `${node.nodeName} output` } : node
    );
    await page.route('**/api/v1/saved-workflows/**/probe', (route) =>
      route.fulfill({
        json: {
          probe: {
            workflowId: 'w1',
            workflowName: 'Invoices',
            graphNodes,
            nodes: results,
            documentName: 'invoice.pdf',
            documentSize: 12345,
            durationMs: 4200,
            finishedAt: '2026-12-22T15:00:00Z'
          }
        }
      })
    );
    await openSeededWorkflow(page, workflows);

    await expect(page.getByText(STALE).first()).toBeVisible();
    await expect(page.getByText('Extract output').first()).toBeVisible();
    if (removed) {
      await openDrawer(page);
      const graph = page.getByLabel('Workflow graph preview');
      await expect(graph.getByText(/✓ /)).toHaveCount(2);
      await page.getByRole('button', { name: 'Timeline' }).click();
      const timeline = page.getByRole('group', { name: 'Node execution timeline' });
      await timeline.getByRole('button', { name: /^Check,/ }).click();
      await expect(page.getByText('Check output').first()).toBeVisible();
    }
    assert.deepEqual(errors, []);
  });
}

test('a restored Probe names its Document although none is chosen', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  const source = {
    id: 'file',
    name: 'Invoice file',
    operation: 'file',
    connectorId: '',
    inputNodeIds: []
  };
  const [ocr, extract] = linearWorkflowNodes();
  const nodes = [
    source,
    { ...ocr!, inputNodeIds: ['file'] },
    { ...extract!, inputNodeIds: ['file'] }
  ];
  const documentName = 'invoice'.repeat(18) + '.pdf';
  await page.route('**/api/v1/saved-workflows/**/probe', (route) =>
    route.fulfill({
      json: {
        probe: {
          workflowId: 'w1',
          workflowName: 'Invoices',
          graphNodes: nodes,
          nodes: defaultProbeNodes(nodes.slice(1)),
          documentName,
          documentSize: 12345,
          durationMs: 4200,
          finishedAt: '2026-12-22T15:00:00Z'
        }
      }
    })
  );
  await page.setViewportSize({ width: 375, height: 800 });
  await openSeededWorkflow(page, workflows, nodes);
  await expect(page.locator('.wf-bar').getByText('Probe finished', { exact: true })).toBeVisible();
  await ensureProbePanelOpen(page);
  const panel = page.getByLabel('Probe panel', { exact: true });
  const chooser = page.getByLabel('Invoice file', { exact: true });
  await expect(panel).toContainText('Choose a Document to run.');
  await expect(panel.getByRole('button', { name: 'Run Probe', exact: true })).toBeDisabled();
  await expect(panel).not.toContainText(documentName);
  await expect(chooser).toHaveJSProperty('files.length', 0);

  const expectNoOverflow = async () => {
    for (const box of [page.locator('html'), page.locator('.wf-input-pane')]) {
      expect(
        await box.evaluate((el) => el.scrollWidth - el.clientWidth),
        String(box)
      ).toBeLessThanOrEqual(0);
    }
  };

  // The panel covers the graph at this width.
  await page.getByRole('button', { name: 'Hide Probe panel' }).click();
  await selectDagNode(page, 'OCR');
  await expect(page.locator('button.graph-node').filter({ hasText: 'Invoice file' })).toContainText(
    documentName
  );
  await page.getByRole('tab', { name: 'Input' }).click();
  const pane = page.locator('.wf-input-pane');
  await expect(pane).toContainText(`${documentName} · 12.1 KB`);
  await expectNoOverflow();

  await page.locator('button.graph-node').filter({ hasText: 'Extract' }).click();
  await page.getByRole('tab', { name: 'Input' }).click();
  await expect(pane.getByText(documentName, { exact: true })).toBeVisible();
  await expectNoOverflow();

  await chooser.setInputFiles({
    name: 'other.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('%PDF-1.4')
  });
  await expect(page.getByText(documentName)).toHaveCount(0);
});

test('restores the saved Probe after a reload', async ({ page }) => {
  const { workflows } = await mockWorkflowFixtures(page);
  const file = {
    id: 'file',
    name: 'Invoice file',
    operation: 'file',
    connectorId: '',
    inputNodeIds: []
  };
  const [ocr, extract] = linearWorkflowNodes();
  const nodes = [
    file,
    { ...ocr!, inputNodeIds: ['file'] },
    extract!,
    { ...extract!, id: 'n3', name: 'Check', inputNodeIds: ['n2'] }
  ];
  const results = [
    defaultProbeNodes(nodes.slice(1, 2))[0],
    {
      nodeId: 'n2',
      nodeName: 'Extract',
      kind: 'llm',
      status: 'failed',
      error: 'The model refused the request.',
      durationMs: 1200
    }
  ];
  let saved: unknown = null;
  await page.route('**/api/v1/saved-workflows/**/probe', (route) =>
    route.fulfill({ json: { probe: saved } })
  );
  await openSeededWorkflow(page, workflows, nodes);
  const bar = page.locator('.wf-bar');
  await expect(bar.getByText('Ready', { exact: true })).toBeVisible();

  saved = {
    workflowId: 'w1',
    workflowName: 'Invoices',
    graphNodes: nodes,
    nodes: results,
    documentName: 'invoice.pdf',
    documentSize: 12345,
    durationMs: 4200,
    finishedAt: '2026-12-22T15:00:00Z'
  };
  // Days after the Probe finished, so its label carries the date.
  await page.clock.setFixedTime(new Date('2026-12-28T12:00:00Z'));
  await page.reload();
  await expect(bar.getByText('Probe failed', { exact: true })).toBeVisible();
  // A restored Probe was saved by definition.
  await expect(page.locator('.wf-unsaved')).toBeEmpty();
  await ensureProbePanelOpen(page);
  await expect(page.getByLabel('Probe panel', { exact: true })).toContainText('4.20 s');
  await expect(page.getByLabel('Probe panel', { exact: true })).toContainText(/Dec\s2[23]/);
  await expect(page.getByRole('textbox', { name: /Error details/ }).first()).toHaveValue(
    'The model refused the request.'
  );

  await openDrawer(page);
  const graph = page.getByLabel('Workflow graph preview');
  await expect(graph.getByText('Not reached')).toHaveCount(1);
  await graph.getByText('OCR', { exact: true }).first().click();
  await expect(page.getByText('Known OCR text').first()).toBeVisible();
  // A completed result carries the stale mark; the failed one selected on open does not.
  await expect(page.getByText(STALE)).toHaveCount(0);
  await page.getByRole('button', { name: 'Timeline' }).click();
  const timeline = page.getByRole('group', { name: 'Node execution timeline' });
  await expect(timeline.getByRole('button', { name: /^Extract,/ })).toBeVisible();

  // Choosing a Document clears the screen; the reload brings the saved Probe back.
  await page.getByLabel('Invoice file', { exact: true }).setInputFiles({
    name: 'other.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('%PDF-1.4')
  });
  await expect(bar.getByText('Ready', { exact: true })).toBeVisible();
  await page.reload();
  await expect(bar.getByText('Probe failed', { exact: true })).toBeVisible();
});

test('opens the Workflow when the saved Probe cannot be read, and ignores a late one', async ({
  page
}) => {
  const { workflows } = await mockWorkflowFixtures(page);
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  let reads = 0;
  await page.route('**/api/v1/saved-workflows/**/probe', async (route) => {
    if (route.request().method() === 'POST') return route.fallback();
    reads += 1;
    if (reads === 1) return route.fulfill({ status: 500, json: { message: 'boom' } });
    await held;
    await route.fulfill({
      json: {
        probe: {
          workflowId: 'w1',
          workflowName: 'Monthly',
          graphNodes: linearWorkflowNodes(),
          nodes: [
            {
              nodeId: 'n2',
              nodeName: 'Extract',
              kind: 'llm',
              status: 'failed',
              error: 'Stale saved error',
              durationMs: 1
            }
          ],
          documentName: 'old.pdf',
          documentSize: 1,
          durationMs: 1,
          finishedAt: '2026-12-22T15:00:00Z'
        }
      }
    });
  });
  await saveLinearWorkflow(page, workflows);
  await expect(page.locator('.wf-bar').getByText('Ready', { exact: true })).toBeVisible();

  // The second read is still pending: the Workflow shows, and choosing a Document wins over it.
  await page.reload();
  await attachFixtureDocument(page);
  const late = page.waitForResponse((response) => response.url().endsWith('/probe'));
  release();
  await (await late).finished();
  const bar = page.locator('.wf-bar');
  await expect(bar.getByText('Probe failed', { exact: true })).toHaveCount(0);
  await expect(bar.getByText('Ready', { exact: true })).toBeVisible();
  await clickRunProbe(page);
  await waitProbeFinished(page);
});

const NOT_SAVED = 'These results were not saved. They will be lost when you leave this page.';

test('an unsaved Probe is announced with its results until the next Probe or Document', async ({
  page
}) => {
  await page.setViewportSize({ width: 375, height: 800 });
  const { workflows } = await mockWorkflowFixtures(page);
  let reply = { status: 200, saved: false };
  let held = Promise.resolve();
  await routeProbeRun(page, async (route) => {
    await held;
    await route.fulfill({
      status: reply.status,
      json: { workflowId: 'w1', saved: reply.saved, nodes: defaultProbeNodes([]) }
    });
  });
  await saveLinearWorkflow(page, workflows);
  await attachFixtureDocument(page);
  const region = page.getByLabel('Result column').locator('.wf-unsaved');
  const run = page.locator('.wf-result').getByRole('button', { name: 'Run', exact: true });
  const input = page.getByRole('tab', { name: 'Input' });
  // The live region is in the page before there is anything to announce.
  await expect(region).toHaveAttribute('role', 'status');
  await expect(region).toBeEmpty();

  let release!: () => void;
  const hold = () => {
    held = new Promise<void>((resolve) => (release = resolve));
  };
  hold();
  await run.click();
  await input.focus();
  release();
  await expect(region).toHaveText(NOT_SAVED);
  await expect(region).toBeInViewport();
  await expect(input).toBeFocused();

  hold();
  await run.click();
  await expect(region).toBeEmpty();
  reply = { status: 200, saved: true };
  release();
  await expect(run).toBeEnabled();
  await expect(region).toBeEmpty();

  reply = { status: 200, saved: false };
  await run.click();
  await expect(region).toHaveText(NOT_SAVED);
  // A failed Probe leaves the unsaved results on screen, so the notice returns with them.
  reply = { status: 500, saved: false };
  await run.click();
  await expect(page.locator('.wf-probe-banner[role="alert"]')).toBeVisible();
  await expect(region).toHaveText(NOT_SAVED);

  await page.getByLabel('Document', { exact: true }).setInputFiles({
    name: 'other.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('%PDF-1.4')
  });
  await expect(region).toBeEmpty();
});

test('Displays show the unsaved notice with results and drop it when an error hides them', async ({
  page
}) => {
  const { workflows } = await mockWorkflowFixtures(page);
  const display = {
    id: 'd1',
    name: 'Result 1',
    operation: 'display',
    displayId: 1,
    connectorId: '',
    inputNodeIds: ['n2']
  };
  let status = 200;
  await routeProbeRun(page, (route) =>
    route.fulfill({
      status,
      json: {
        workflowId: 'w1',
        saved: false,
        nodes: [
          {
            nodeId: 'd1',
            nodeName: 'Result 1',
            kind: 'display',
            status: 'completed',
            text: 'done',
            durationMs: 0
          }
        ]
      }
    })
  );
  await openSeededWorkflow(page, workflows, [...linearWorkflowNodes(), display]);
  await attachFixtureDocument(page);
  await clickRunProbe(page);
  const column = page.getByLabel('Result column');
  await expect(column.getByRole('article')).toBeVisible();
  await expect(column.locator('.wf-unsaved')).toHaveText(NOT_SAVED);
  status = 500;
  await clickRunProbe(page);
  await expect(column.getByRole('alert')).toBeVisible();
  await expect(column.locator('.wf-unsaved')).toBeEmpty();
});
