import { test, expect, devices } from '@playwright/test';

/**
 * Touch-target checks. A separate file because devices[...] cannot be applied inside a
 * describe group — it forces a new worker, so it has to be top-level.
 */
test.use({ ...devices['Pixel 5'] });

test.beforeEach(async ({ page }) => {
  await page.goto('/');
  await expect(page.locator('h1.page-title')).toBeVisible();
});

// If this fails, every other assertion in this file is meaningless: the media query
// that drives the 44px expansion never applied, so nothing was actually being tested.
test('the pointer really is coarse', async ({ page }) => {
  expect(await page.evaluate(() => matchMedia('(pointer: coarse)').matches)).toBe(true);
});

test('the table sort control meets the 44px target on a touch device', async ({ page }) => {
  const sort = page.locator('.table-sort').first();
  await expect(sort).toBeVisible();
  const h = await sort.evaluate((el) => el.getBoundingClientRect().height);
  expect(h).toBeGreaterThanOrEqual(44);
});

test('the segmented control indicator fills the taller touch segment', async ({ page }) => {
  const [thumb, button] = await page.locator('.seg').first().evaluate((el) =>
    [el.querySelector('.seg-thumb'), el.querySelector('.seg-btn')].map((node) => node!.getBoundingClientRect().height));
  expect(button).toBeGreaterThanOrEqual(44);
  expect(thumb).toBe(button);
});

test('tabs fit a narrow row while keeping their 44px touch targets', async ({ page }) => {
  const list = page.getByRole('tablist', { name: 'Result view' });
  const layout = await list.evaluate((el) => {
    el.style.inlineSize = '48px';
    return {
      overflow: el.scrollWidth - el.clientWidth,
      tabs: Array.from(el.querySelectorAll('[role="tab"]'), (tab) => {
        const { top, width, height } = tab.getBoundingClientRect();
        return { top, width, height };
      }),
    };
  });
  expect(layout.overflow).toBe(0);
  expect(layout.tabs).toHaveLength(2);
  expect(new Set(layout.tabs.map(({ top }) => top)).size).toBe(2);
  for (const { width, height } of layout.tabs) {
    expect(width).toBeGreaterThanOrEqual(44);
    expect(height).toBeGreaterThanOrEqual(44);
  }
});

test('coarse-pointer controls are not stacked on top of each other', async ({ page }) => {
  const sort = page.locator('.table-sort').first();
  // elementFromPoint answers in viewport coordinates. The showcase puts this sort control
  // thousands of pixels down the page, so an unscrolled probe hits empty space, returns null
  // and the assertion below passes without ever testing a neighbour.
  await sort.scrollIntoViewIfNeeded();
  const box = await sort.boundingBox();
  // WCAG 2.2 SC 2.5.8 spacing: neighbours must sit outside a 24px circle around the target.
  // Our own container is not a competing target, so anything containing el does not count.
  const crowded = await sort.evaluate((el) => {
    const r = el.getBoundingClientRect();
    const cx = r.left + r.width / 2, cy = r.top + r.height / 2;
    const probe = 24;
    const above = document.elementFromPoint(cx, cy - probe);
    return !!above && above !== el && !el.contains(above) && !above.contains(el);
  });
  expect(crowded).toBe(false);
  expect(box).not.toBeNull();
});
test('controls outside the .btn family still meet the 44px target', async ({ page }) => {
  const selectors = ['.input', '.price-input', '.copy-btn', '.dd-trigger', '.theme-btn',
    '.loading-search', '.timeline-details summary', '.run-btn', '.gf-json .jsonline', '.gf-index a'];
  const heights = await page.evaluate((list) => Object.fromEntries(list.map((selector) => {
    const el = document.querySelector(selector);
    return [selector, el ? el.getBoundingClientRect().height : -1];
  })), selectors);
  for (const selector of selectors) expect(heights[selector], selector).toBeGreaterThanOrEqual(44);
});

test('a tap does not leave the Run button in its hover state', async ({ page }) => {
  const btn = page.locator('#run .run-btn');
  await btn.scrollIntoViewIfNeeded();
  await btn.tap();
  await expect(btn).toHaveCSS('filter', 'none');
});

test('the SplitPane knob answers a tap 44px wide', async ({ page }) => {
  const knob = page.locator('.knob').first();
  await knob.scrollIntoViewIfNeeded();
  const hits = await knob.evaluate((el) => {
    const r = el.getBoundingClientRect();
    const cx = r.left + r.width / 2, cy = r.top + r.height / 2;
    return [-20, 20].map((dx) => el.contains(document.elementFromPoint(cx + dx, cy)));
  });
  expect(hits).toEqual([true, true]);
});
