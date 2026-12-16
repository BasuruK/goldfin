import { expect, test } from '@playwright/test';

function node(id: string, ...inputNodeIds: string[]) {
  return { id, name: id, connectorId: 'ocr', inputNodeIds };
}

function folder(name: string, nodes: ReturnType<typeof node>[]) {
  const createdAt = '2026-01-01T00:00:00Z';
  return { id: name, name, graphId: name, graphName: name, createdAt, updatedAt: createdAt, nodes };
}

test('Workflow folders map the linked branches while Node Graphs keep their sheets', async ({
  page
}) => {
  const master = folder('Master', [
    node('Extract', 'OCR'),
    node('Display', 'Extract'),
    node('OCR'),
    node('Parse', 'Extract'),
    node('Output', 'Parse')
  ]);
  await page.route('**/api/v1/workflows', (route) =>
    route.fulfill({ json: { workflows: [master] } })
  );
  await page.route('**/api/v1/saved-workflows', (route) =>
    route.fulfill({ json: { workflows: [master] } })
  );
  await page.goto('/workflows/');
  const map = page.getByRole('img', { name: /Node map/ });
  await expect(map).toBeVisible();
  await expect(map.locator('rect')).toHaveCount(5);
  await expect(map.locator('path')).toHaveCount(4);
  await expect(map).toHaveAccessibleName(/Extract to Display.*Extract to Parse.*Parse to Output/);
  const link = page.getByRole('link', { name: 'Master' });
  await link.focus();
  await expect(link).toHaveAttribute('href', '/workflows/editor/?id=Master');
  await expect(page.getByRole('button', { name: 'Delete Master' })).toBeVisible();
  await page.goto('/graphs/');
  await expect(map).toHaveCount(0);
  await expect(page.getByRole('list', { name: 'Node preview' })).toContainText('+2 more');
});

test('empty and large Workflows keep the full node count and a bounded preview', async ({
  page
}) => {
  const chain = Array.from({ length: 1000 }, (_, i) =>
    i ? node(String(i), String(i - 1)) : node('0')
  );
  const workflows = [folder('Empty', []), folder('Large', chain)];
  await page.route('**/api/v1/workflows', (route) => route.fulfill({ json: { workflows } }));
  await page.route('**/api/v1/saved-workflows', (route) => route.fulfill({ json: { workflows } }));
  await page.goto('/workflows/');
  const empty = page.getByRole('group', { name: 'Empty' });
  await expect(empty).toContainText('0 nodes');
  await expect(empty.getByRole('img')).toHaveCount(0);
  const large = page.getByRole('group', { name: 'Large' });
  await expect(large).toContainText('1000 nodes');
  await expect(large.getByRole('img')).toHaveAccessibleName(/5 of 1000 nodes/);
  await expect(large.getByRole('img').locator('path')).toHaveCount(4);
  await expect(large.getByText('+995')).toBeVisible();
});
