import { expect, test, type Locator } from '@playwright/test';
import { boxOf } from './support.ts';

/* The shell's own behaviour: focus return, theme application and the boundary
   between a rail and a drawer. These are the rules the shell module owns, so
   they are tested here rather than inside any one route. */

test('Escape with nothing open leaves focus where the user left it', async ({ page }) => {
  await page.goto('/connectors/');

  const link = page.getByRole('link', { name: 'Connectors' });
  await link.focus();
  await expect(link).toBeFocused();

  await page.keyboard.press('Escape');

  await expect(link).toBeFocused();
});

test('a stored desktop collapse does not shrink the mobile drawer', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('goldfin.sidebar', 'collapsed'));
  await page.setViewportSize({ width: 375, height: 720 });
  await page.goto('/');

  await page.getByRole('button', { name: 'Open navigation' }).click();

  const sidebar = page.locator('#primary-nav');
  await expect(page.getByText('Goldfin', { exact: true })).toBeVisible();
  expect((await boxOf(sidebar)).width).toBeCloseTo(258, 3);

  // `display: revert` rolled this back to the user-agent sheet rather than to
  // app.css, so the name and the role sat on one line inside the drawer.
  await expect(page.locator('.profile-meta')).toHaveCSS('display', 'grid');
});

test('the profile menu leads with a theme button that states the theme by icon', async ({
  page
}) => {
  await page.goto('/');
  await page.locator('.profile').click();

  const menu = page.locator('#profile-menu');
  const swap = menu.locator('.theme-swap');

  // Top of the menu, with the separator below it and Settings after that.
  const order = await menu.evaluate((node) => [...node.children].map((n) => n.className));
  expect(order[0]).toContain('theme-swap');
  expect(order[1]).toContain('menu-sep');
  expect(order[2]).toContain('dd-opt');

  // Icon-only means no text content at all, and the name carries the action.
  await expect(swap).toHaveText('');
  await expect(swap).toHaveAttribute('aria-label', 'Switch to light theme');
  expect(await swap.evaluate((n) => getComputedStyle(n).boxShadow)).toContain('inset');

  // The icon names the theme you are in (Lineicons moon in dark, sun in light).
  await expect(swap.locator('.icon')).toHaveClass(/lni-moon-half-right-5/);

  await swap.click();
  await expect(swap).toHaveAttribute('aria-label', 'Switch to dark theme');
  await expect(swap.locator('.icon')).toHaveClass(/lni-sun-1/);
  await expect(page.locator('body')).toHaveAttribute('data-theme', 'light');
});

test('the theme button repaints the shell, not just the attribute', async ({ page }) => {
  await page.goto('/');
  await page.locator('.profile').click();

  /* The attribute alone proved nothing. `light-dark()` resolves against the
     color-scheme of the element that DECLARES the token, and the tokens are on
     :root while the toggle writes the attribute to body — so setting it on the
     body repainted the native controls and left every token on its dark value.
     This is the check that would have caught it. */
  const nav = page.locator('#primary-nav');
  const swap = page.locator('.theme-swap');
  const darkBg = await nav.evaluate((n) => getComputedStyle(n).backgroundColor);

  await swap.click();

  await expect
    .poll(() => nav.evaluate((n) => getComputedStyle(n).backgroundColor))
    .not.toBe(darkBg);
  // And back again, so the toggle is not one-way.
  await swap.click();
  await expect.poll(() => nav.evaluate((n) => getComputedStyle(n).backgroundColor)).toBe(darkBg);
});

test('the theme button is compact, not stretched across the menu', async ({ page }) => {
  await page.goto('/');
  await page.locator('.profile').click();

  const menu = page.locator('#profile-menu');
  const swap = menu.locator('.theme-swap');
  const button = await boxOf(swap);
  const menuBox = await boxOf(menu);
  // A full-width bar holding one icon reads as a broken row, so the button is
  // sized to the glyph. Square-ish, not a menu-width strip.
  expect(button.width).toBeLessThan(48);
  expect(button.width).toBeLessThan(menuBox.width / 2);
  // Start-aligned so it shares an optical line with the Settings icon below.
  // Compared on the glyphs, not the borders: the row below has its own pad.
  const centre = async (locator: Locator) => {
    const box = await boxOf(locator);
    return box.x + box.width / 2;
  };
  expect(await centre(swap.locator('.icon'))).toBeCloseTo(
    await centre(menu.locator('.dd-opt .icon')),
    0
  );
});

test('Settings carries no theme control', async ({ page }) => {
  await page.goto('/settings/');

  // One place to set it, or there is somewhere for it to be wrong.
  await expect(page.getByRole('radio', { name: 'Dark' })).toHaveCount(0);
  await expect(page.getByRole('radio', { name: 'Light' })).toHaveCount(0);
  await expect(page.getByText('Theme', { exact: true })).toHaveCount(0);
  await expect(page.getByLabel('Display name')).toBeVisible();
});

test('the collapsed rail centres every icon on the rail', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 820 });
  await page.goto('/');
  await page.locator('#primary-nav').getByRole('button', { name: 'Collapse navigation' }).click();
  await expect
    .poll(() => page.locator('#primary-nav').evaluate((n) => n.getBoundingClientRect().width))
    .toBe(64);

  const centres = await page.evaluate(() => {
    const find = (selector: string) => {
      const el = document.querySelector(selector);
      if (!el) throw new Error(`${selector} is missing`);
      return el;
    };
    const mid = (el: Element) => {
      const r = el.getBoundingClientRect();
      return +(r.x + r.width / 2).toFixed(1);
    };
    const nav = find('#primary-nav').getBoundingClientRect();
    return {
      rail: +(nav.x + nav.width / 2).toFixed(1),
      mark: mid(find('.brand-mark')),
      links: [...document.querySelectorAll('.nav-link > .icon, .nav-disclosure > svg')]
        .filter((el) => getComputedStyle(el).visibility !== 'hidden')
        .map(mid),
      avatar: mid(find('.profile-avatar'))
    };
  });

  // A flex `gap` outlives the sibling it separated, so centring the row used to
  // count a gap with no visible content and every icon sat left of centre.
  expect(centres.mark).toBe(centres.rail);
  expect(centres.links).toEqual(centres.links.map(() => centres.rail));
  expect(centres.avatar).toBe(centres.rail);
});

test('a closed drawer is inert on a narrow viewport', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 720 });
  await page.goto('/');

  const sidebar = page.locator('#primary-nav');
  await expect(sidebar).toHaveAttribute('inert', '');

  await page.getByRole('button', { name: 'Open navigation' }).click();

  await expect(sidebar).not.toHaveAttribute('inert', '');
});

test('the rail is collapsed from inside the rail, not from the top bar', async ({ page }) => {
  await page.goto('/');

  const nav = page.locator('#primary-nav');
  const toggle = nav.getByRole('button', { name: 'Collapse navigation' });
  await expect(toggle).toBeVisible();

  // Above the breakpoint the top bar holds only the theme control, so the
  // rail toggle is not duplicated there.
  await expect(
    page.locator('.topbar').getByRole('button', { name: 'Open navigation' })
  ).toBeHidden();

  await toggle.click();

  await expect(nav.getByRole('button', { name: 'Expand navigation' })).toBeVisible();
});

test('the brand row carries the Goldfin mark and an edge-straddling collapse toggle', async ({
  page
}) => {
  await page.goto('/');

  // The real mark, not the placeholder ring it replaced.
  const mark = page.locator('.brand-mark');
  await expect(mark).toBeVisible();
  expect(await mark.locator('path').count()).toBeGreaterThan(1);

  const nav = await boxOf(page.locator('#primary-nav'));
  const toggle = page.locator('#primary-nav').getByRole('button', { name: 'Collapse navigation' });
  const box = await boxOf(toggle);
  // Straddling means half out: the overhang has to be about half the button,
  // not merely positive. A margin alone can push a button past an edge but
  // cannot centre it on one.
  expect(box.x + box.width - (nav.x + nav.width)).toBeGreaterThan(box.width / 2 - 2);
  const radius = await toggle.evaluate((node) => getComputedStyle(node).borderRadius);
  expect(radius).toBe('7px');
  expect(box.height).toBeGreaterThan(box.width);
});

test('the collapse handle keeps at least a 40px desktop hit area', async ({ page }) => {
  await page.goto('/');

  const pill = page.locator('#primary-nav').getByRole('button', { name: 'Collapse navigation' });
  const visible = await boxOf(pill);
  // Small enough to read as a handle on the bar rather than a second control.
  expect(visible.width).toBeLessThan(30);
  const target = await hitArea(pill);
  expect(target.width).toBeGreaterThanOrEqual(40);
  expect(target.height).toBeGreaterThanOrEqual(40);
});

test('the rail text exits on a transition rather than being removed from the DOM', async ({
  page
}) => {
  await page.goto('/');
  const label = page.locator('.nav-label').first();
  // Still the link's accessible name once collapsed, so it must stay in the DOM.
  await expect(page.getByRole('link', { name: 'Home', exact: true })).toBeVisible();

  const trace = await label.evaluate(async (node) => {
    const toggle = document.querySelector(
      '#primary-nav .brand button[aria-controls="primary-nav"]'
    );
    if (!(toggle instanceof HTMLElement)) throw new Error('brand toggle is missing');

    const before = Number(getComputedStyle(node).opacity);
    toggle.click();
    // Let Svelte apply the collapsed class, then sample the actual CSS transition.
    await Promise.resolve();
    const transition = node
      .getAnimations()
      .find(
        (animation) =>
          animation instanceof CSSTransition && animation.transitionProperty === 'opacity'
      );
    if (!transition?.effect) throw new Error('rail label did not start an opacity transition');
    const { duration } = transition.effect.getComputedTiming();
    if (typeof duration !== 'number' || duration <= 0) {
      throw new Error('rail label opacity transition needs a positive duration');
    }

    // Seeking avoids relying on the CI runner scheduling a frame in this short fade.
    transition.pause();
    transition.currentTime = duration / 2;
    const between = Number(getComputedStyle(node).opacity);
    transition.finish();
    return { before, between, display: getComputedStyle(node).display };
  });

  expect(trace.display).not.toBe('none');
  expect(trace.before).toBe(1);
  expect(trace.between).toBeGreaterThan(0);
  expect(trace.between).toBeLessThan(1);

  // And the collapsed rail keeps the name for assistive tech at zero width.
  await expect
    .poll(() => label.evaluate((n) => +n.getBoundingClientRect().width.toFixed(1)))
    .toBe(0);
  await expect(page.getByRole('link', { name: 'Home', exact: true })).toHaveCount(1);
});

test('the collapse toggle straddles the edge in the collapsed rail too', async ({ page }) => {
  await page.goto('/');
  await page.locator('#primary-nav').getByRole('button', { name: 'Collapse navigation' }).click();
  await expect
    .poll(() => page.locator('#primary-nav').evaluate((node) => node.getBoundingClientRect().width))
    .toBe(64);

  const nav = await boxOf(page.locator('#primary-nav'));
  const box = await boxOf(
    page.locator('#primary-nav').getByRole('button', { name: 'Expand navigation' })
  );
  // Absolute positioning is what keeps this true at both widths.
  expect(box.x + box.width - (nav.x + nav.width)).toBeGreaterThan(box.width / 2 - 2);
});

test('work links follow Home and are available while Integrations is closed', async ({ page }) => {
  await page.goto('/playground/');
  const nav = page.getByRole('navigation', { name: 'Primary' });
  const group = nav.getByRole('button', { name: 'Integrations', exact: true });
  for (const label of ['Build', 'Context', 'Evaluations', 'Integrations']) {
    await expect(nav.getByRole('button', { name: label })).toHaveAttribute('aria-expanded', 'true');
  }
  await group.click();
  await expect(nav.getByRole('link')).toHaveText([
    'Home',
    'Workflows',
    'Node Graphs',
    'Prompts',
    'Playground',
    'Test Data',
    'Tests & Evals'
  ]);
  await expect(nav.locator('#context-links').getByRole('link')).toHaveText([
    'Prompts',
    'Playground'
  ]);
  await expect(nav.getByRole('link', { name: 'Playground', exact: true })).toHaveAttribute(
    'aria-current',
    'page'
  );
});

test('Evaluations links open their own pages and mark the current link', async ({ page }) => {
  await page.route('**/api/v1/datasets', (route) => route.fulfill({ json: { datasets: [] } }));
  await page.goto('/');
  const links = page.locator('#evaluations-links');
  for (const name of ['Test Data', 'Tests & Evals']) {
    const link = links.getByRole('link', { name, exact: true });
    await link.click();
    await expect(page.getByRole('heading', { name, exact: true })).toBeVisible();
    await expect(link).toHaveAttribute('aria-current', 'page');
  }
});

test('Connectors is grouped under the Integrations disclosure', async ({ page }) => {
  await page.goto('/');

  const group = page.getByRole('button', { name: 'Integrations', exact: true });
  await expect(group).toBeVisible();
  const links = page.locator('#integrations-links');
  await expect(links.getByRole('link')).toHaveText(['Connectors']);
  await group.click();
  await expect(links).toBeHidden();
  await group.click();
  await expect(links.getByRole('link', { name: 'Connectors', exact: true })).toBeVisible();
});

test('a collapsed rail keeps the Integrations control without showing child links', async ({
  page
}) => {
  await page.goto('/');
  await page.locator('#primary-nav').getByRole('button', { name: 'Collapse navigation' }).click();

  await expect(page.getByRole('button', { name: 'Integrations', exact: true })).toBeVisible();
  await expect(page.locator('#integrations-links')).toBeHidden();
  // The rail keeps its width: a heading word must never be what sets it. The
  // grid column animates, so this waits for the rail rather than sampling it
  // mid-slide.
  await expect
    .poll(() => page.locator('#primary-nav').evaluate((node) => node.getBoundingClientRect().width))
    .toBe(64);
});

test.describe('on a touch device', () => {
  test.use({ viewport: { width: 375, height: 720 }, hasTouch: true, isMobile: true });

  test('the controls that open and close navigation meet the 44px touch target', async ({
    page
  }) => {
    await page.goto('/');

    await expect(page.locator('#primary-nav .brand-knob')).toBeHidden();
    const opener = await hitArea(page.getByRole('button', { name: 'Open navigation' }));
    expect(opener.width).toBeGreaterThanOrEqual(44);
    expect(opener.height).toBeGreaterThanOrEqual(44);

    await page.getByRole('button', { name: 'Open navigation' }).click();

    const closer = await hitArea(page.getByRole('button', { name: 'Close navigation' }).first());
    expect(closer.width).toBeGreaterThanOrEqual(44);
    expect(closer.height).toBeGreaterThanOrEqual(44);
  });
});

/* The clickable area of a control, including any pseudo-element that extends it.
   `.nav-pill` and the toggle keep a small visible box and a larger target, so
   the visible box alone under-reports what the user can actually press. */
async function hitArea(locator: Locator): Promise<{ width: number; height: number }> {
  return locator.evaluate((node) => {
    const r = node.getBoundingClientRect();
    const after = getComputedStyle(node, '::after');
    const px = (value: string) => parseFloat(value) || 0;
    return {
      width: r.width - px(after.left) - px(after.right),
      height: r.height - px(after.top) - px(after.bottom)
    };
  });
}

test('profile persists a long name and a picture and supports removal', async ({ page }) => {
  await page.goto('/settings/');
  const name = 'Aleksandra Wiśniewska-Kowalczyk de la Cruz';
  await page.getByLabel('Display name').fill(name);
  const file = page.locator('input[type=file]');
  await file.setInputFiles({
    name: 'broken.png',
    mimeType: 'image/png',
    buffer: Buffer.from('broken')
  });
  await expect(page.getByRole('alert')).toContainText('Could not read');
  await file.setInputFiles({
    name: 'avatar.png',
    mimeType: 'image/png',
    buffer: await page.locator('.avatar').screenshot()
  });
  await page.getByRole('button', { name: 'Save profile' }).click();
  await page.reload();
  await expect(page.locator('.profile-name')).toHaveText(name);
  await expect(page.locator('.profile img')).toBeVisible();
  await page.getByRole('button', { name: 'Remove' }).click();
  await page.getByLabel('Display name').fill('李');
  await page.getByRole('button', { name: 'Save profile' }).click();
  await expect(page.locator('.profile-avatar')).toHaveText('李');
  await page.setViewportSize({ width: 320, height: 700 });
  await expect(page.getByRole('button', { name: 'Save profile' })).toBeInViewport();
  expect(await page.locator('main').evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
});
