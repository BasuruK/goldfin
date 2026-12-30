import assert from 'node:assert/strict';
import { expect, test, type Page, type Route } from '@playwright/test';
import { boxOf, mockConnectorApi, mockPromptListApi } from './support.ts';

const CREATED = '2026-01-01T00:00:00Z';

const stored = (id: string, name: string) => ({
  id,
  name,
  mediaType: 'application/pdf',
  size: 2048,
  uploadedAt: CREATED
});
// Two Documents may share a name, so the short id has to tell them apart.
const DOCUMENTS = [
  stored('0a1b2c3d-0000-0000-0000-000000000001', 'invoice.pdf'),
  stored('9f8e7d6c-0000-0000-0000-000000000002', 'invoice.pdf')
];

interface Setup {
  datasetId?: string;
  /** Adds an LLM node that reads the Document straight from the Dataset node. */
  llm?: boolean;
  dataset?: (route: Route) => unknown;
  probe?: (route: Route) => unknown;
}

const listing =
  (documents = DOCUMENTS) =>
  (route: Route) =>
    route.fulfill({ json: { id: 'ds1', name: 'Invoices', createdAt: CREATED, documents } });

const probed = (route: Route, extra: object[] = []) =>
  route.fulfill({
    json: {
      workflowId: 'w1',
      saved: true,
      nodes: [
        { nodeId: 'd', nodeName: 'Dataset', kind: 'dataset', status: 'completed', durationMs: 0 },
        {
          nodeId: 'n1',
          nodeName: 'OCR',
          kind: 'ocr',
          status: 'completed',
          text: 'Known OCR text',
          durationMs: 1000
        },
        ...extra
      ]
    }
  });

const EXTRACTED = {
  nodeId: 'n2',
  nodeName: 'Extract',
  kind: 'llm',
  status: 'completed',
  text: 'Parsed LLM text',
  durationMs: 1000
};

/** Opens a saved Dataset → OCR Workflow. `datasetId: ''` leaves the Dataset node unset. */
async function openWorkflow(
  page: Page,
  { datasetId = 'ds1', llm = false, dataset = listing(), probe }: Setup = {}
) {
  const workflow = {
    id: 'w1',
    name: 'Invoices',
    graphId: 'g1',
    graphName: 'Invoice extraction',
    createdAt: CREATED,
    updatedAt: CREATED,
    nodes: [
      {
        id: 'd',
        name: 'Dataset',
        operation: 'dataset',
        connectorId: '',
        inputNodeIds: [] as string[],
        ...(datasetId ? { datasetId } : {})
      },
      { id: 'n1', name: 'OCR', connectorId: 'ocr', inputNodeIds: ['d'] },
      ...(llm
        ? [
            {
              id: 'n2',
              name: 'Extract',
              connectorId: 'llm',
              modelId: 'gpt-4o',
              promptId: 'p1',
              inputNodeIds: ['d']
            }
          ]
        : [])
    ]
  };
  await mockConnectorApi(page, {
    saved: [
      {
        id: 'ocr',
        name: 'Azure OCR',
        providerType: 'azure_document_intelligence',
        baseUrl: 'https://ocr.example.cognitiveservices.azure.com'
      },
      {
        id: 'llm',
        name: 'OpenAI',
        providerType: 'openai',
        baseUrl: 'https://api.openai.com/v1',
        llmApiMode: 'responses',
        models: [{ id: 'gpt-4o', enabled: true }]
      }
    ]
  });
  await mockPromptListApi(page, [
    {
      id: 'p1',
      name: 'Extract',
      createdAt: CREATED,
      latestVersion: { id: 'v1', version: 1, content: 'body', createdAt: CREATED }
    }
  ]);
  await page.route('**/api/v1/datasets/ds1', dataset);
  await page.route('**/api/v1/saved-workflows/w1', (route) => route.fulfill({ json: workflow }));
  await page.route('**/api/v1/saved-workflows/w1/probe', (route) =>
    route.request().method() === 'GET'
      ? route.fulfill({ json: { probe: null } })
      : (probe?.(route) ?? probed(route, llm ? [EXTRACTED] : []))
  );
  await page.goto('/workflows/editor/?id=w1');
  await expect(page.locator('.wf-saved')).toContainText('Invoices');
  const show = page.getByRole('button', { name: 'Show Probe panel' });
  if (await show.isVisible()) await show.click();
  return workflow;
}

const panel = (page: Page) => page.getByRole('complementary', { name: 'Probe panel' });
const picker = (page: Page) => panel(page).getByRole('button', { name: 'Dataset' });
const runButton = (page: Page) => page.getByRole('button', { name: 'Run Probe', exact: true });

async function choose(page: Page, shortId: string) {
  await picker(page).press('Enter');
  await page.getByRole('option', { name: new RegExp(shortId) }).click();
}

test('lists the Documents instead of the upload control and Probes the chosen one', async ({
  page
}) => {
  const bodies: string[] = [];
  await openWorkflow(page, {
    probe: (route) => {
      bodies.push(route.request().postData() ?? '');
      return probed(route);
    }
  });
  await expect(picker(page)).toContainText('Choose a Document');
  await expect(page.locator('input[type="file"]')).toHaveCount(0);
  await expect(panel(page)).not.toContainText('Missing Connector');
  await expect(runButton(page)).toBeDisabled();

  await picker(page).press('Enter');
  await expect(page.getByRole('option')).toHaveText([
    'invoice.pdf · ID 0a1b2c3d',
    'invoice.pdf · ID 9f8e7d6c'
  ]);
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  // The closed control still says which of the two same-named Documents is chosen.
  await expect(picker(page)).toContainText('invoice.pdf · ID 9f8e7d6c');
  await expect(runButton(page)).toBeEnabled();
  await page.keyboard.press('ControlOrMeta+Enter');

  await expect(page.getByRole('region', { name: 'Result column' })).toContainText('Known OCR text');
  assert.equal(bodies.length, 1);
  assert.match(bodies[0] ?? '', /name="documentId"\r\n\r\n9f8e7d6c-/);
  assert.doesNotMatch(bodies[0] ?? '', /name="document"/);
});

test('keeps a long Document name inside the picker', async ({ page }) => {
  const name = `${'ACME Holdings quarterly consolidated invoice '.repeat(3)}.pdf`;
  await openWorkflow(page, { dataset: listing([stored('aaaaaaaa-1', name)]) });
  await choose(page, 'aaaaaaaa');
  const trigger = await boxOf(picker(page));
  const label = await boxOf(picker(page).getByText(name));
  expect(label.y).toBeGreaterThanOrEqual(trigger.y);
  expect(label.y + label.height).toBeLessThanOrEqual(trigger.y + trigger.height);
});

test('drops the chosen Document when the Node Graph moves to another Dataset', async ({ page }) => {
  await page.route('**/api/v1/datasets/ds2', listing([stored('5e5e5e5e-2', 'receipt.pdf')]));
  const workflow = await openWorkflow(page);
  await choose(page, '0a1b2c3d');
  Object.assign(workflow.nodes[0]!, { datasetId: 'ds2' });
  await runButton(page).click();

  await expect(page.getByText('The linked Node Graph changed.').first()).toBeVisible();
  await expect(picker(page)).toContainText('Choose a Document');
  await expect(runButton(page)).toBeDisabled();
  await choose(page, '5e5e5e5e');
  await expect(picker(page)).toContainText('receipt.pdf');
});

test('names the chosen Document where the results show the Dataset node', async ({ page }) => {
  await openWorkflow(page, { llm: true });
  await choose(page, '0a1b2c3d');
  await runButton(page).click();

  await page.getByRole('tab', { name: 'Input' }).click();
  // The pane sits beside the tab strip, not inside its tabpanel.
  const input = page.getByRole('region', { name: 'Result column' });
  await expect(input.getByRole('heading', { level: 3 })).toHaveText(/Dataset\s*Dataset/);
  await expect(input).toContainText('invoice.pdf');

  await page.getByRole('button', { name: /^Nodes /, expanded: false }).click();
  await expect(page.locator('.graph-node').filter({ hasText: 'invoice.pdf' })).toContainText(
    'Dataset'
  );
  await page.getByRole('button', { name: 'Timeline' }).click();
  const bar = (name: string) =>
    page.getByRole('button', { name: new RegExp(`^${name}, completed`) }).locator('.bar');
  const ocr = await bar('OCR').evaluate((element) => getComputedStyle(element).backgroundColor);
  // The Dataset step calls no provider, so it is drawn like File and Display, not like OCR.
  await expect(bar('Dataset')).not.toHaveCSS('background-color', ocr);
});

test('links an empty Dataset to it in Test Data', async ({ page }) => {
  await openWorkflow(page, { dataset: listing([]) });
  await expect(panel(page)).toContainText('Invoices has no Documents yet.');
  await expect(panel(page).getByRole('link', { name: 'Test Data' })).toHaveAttribute(
    'href',
    '/evaluations/test-data/?dataset=ds1'
  );
  await expect(picker(page)).toHaveCount(0);
  await expect(runButton(page)).toBeDisabled();
});

test('asks for a Dataset when the Dataset node names none', async ({ page }) => {
  await openWorkflow(page, { datasetId: '' });
  await expect(panel(page)).toContainText('Choose a Dataset on the Dataset node in Node Graphs');
  await expect(picker(page)).toHaveCount(0);
  await expect(runButton(page)).toBeDisabled();
});

test('shows loading, then a failure that Retry recovers from', async ({ page }) => {
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  let attempts = 0;
  await openWorkflow(page, {
    dataset: async (route) => {
      attempts += 1;
      if (attempts > 1) return listing()(route);
      await held;
      return route.fulfill({ status: 404, json: { message: 'Dataset not found.' } });
    }
  });
  await expect(panel(page).getByRole('status').filter({ hasText: 'Documents' })).toHaveText(
    'Loading Documents…'
  );
  release();
  await expect(panel(page).getByRole('alert')).toHaveText('Dataset not found.');
  await panel(page).getByRole('button', { name: 'Retry' }).press('Enter');
  await expect(picker(page)).toContainText('Choose a Document');
  await expect(picker(page)).toBeFocused();
  await expect(panel(page).getByRole('alert')).toHaveCount(0);
});

test('shows why the API refused the stored Document', async ({ page }) => {
  const message = "This Document is not in the Workflow's Dataset. It may have been deleted.";
  await openWorkflow(page, {
    probe: (route) => route.fulfill({ status: 410, json: { message } })
  });
  await choose(page, '9f8e7d6c');
  await runButton(page).click();
  await expect(page.getByRole('region', { name: 'Result column' }).getByRole('alert')).toHaveText(
    message
  );
});
