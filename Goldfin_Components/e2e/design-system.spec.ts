import { test, expect, devices } from '@playwright/test';

/**
 * The point of this file: the motion and accessibility claims in DESIGN.md were all
 * reasoned from the stylesheet. This renders them. Anything here that fails is a real
 * defect, not a style opinion.
 */

test.beforeEach(async ({ page }) => {
  await page.goto('/');
  await expect(page.locator('h1.page-title')).toBeVisible();
});

/* ── focus restoration: the risk named as unverified in DESIGN.md ───────── */

test('closing a dialog returns focus to the control that opened it', async ({ page }) => {
  const trigger = page.getByRole('button', { name: 'New test suite' });
  await trigger.click();

  const dialog = page.locator('dialog.modal[open], .modal[data-state="open"], [role="dialog"]').first();
  await expect(dialog).toBeVisible();

  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();

  // The dialog may need a beat to hand focus back.
  await expect.poll(async () => {
    const tag = await page.evaluate(() => document.activeElement?.tagName ?? '');
    const text = await page.evaluate(() => document.activeElement?.textContent?.trim() ?? '');
    return `${tag}:${text}`;
  }, { timeout: 2000 }).toContain('New test suite');
});

test('focus does not fall back to body after any dialog closes', async ({ page }) => {
  const trigger = page.getByRole('button', { name: 'Delete suite' });
  await trigger.click();
  await page.keyboard.press('Escape');
  await page.waitForTimeout(400);
  const onBody = await page.evaluate(() => document.activeElement === document.body);
  expect(onBody).toBe(false);
});

/* ── F2: the dialog must be centred, including during its entrance ──────── */

test('the dialog is centred in the viewport, not merely near it', async ({ page }) => {
  await page.getByRole('button', { name: 'New test suite' }).click();
  const dialog = page.locator('.modal').first();
  await expect(dialog).toBeVisible();

  const drift = await page.evaluate(() => {
    const el = document.querySelector('.modal') as HTMLElement;
    const r = el.getBoundingClientRect();
    return Math.abs((r.left + r.width / 2) - window.innerWidth / 2);
  });
  expect(drift).toBeLessThan(2);
});

test('the entrance keyframe keeps the dialog centred on its first painted frame', async ({ page }) => {
  await page.getByRole('button', { name: 'New test suite' }).click();
  // Sample the entrance itself rather than the settled state: the old keyframe dropped
  // the centring translate for the whole 200ms.
  const worst = await page.evaluate(async () => {
    let worst = 0;
    for (let i = 0; i < 12; i++) {
      const el = document.querySelector('.modal') as HTMLElement | null;
      if (el) {
        const r = el.getBoundingClientRect();
        worst = Math.max(worst, Math.abs((r.left + r.width / 2) - window.innerWidth / 2));
      }
      await new Promise((r) => requestAnimationFrame(r));
    }
    return worst;
  });
  expect(worst).toBeLessThan(2);
});

test('the mosaic band does not grow just because a description wrapped', async ({ page }) => {
  // The two headers have very different heights. A band masked in percent would render
  // the decoration at two different sizes for no reason other than line count.
  const band = async (label: string) => {
    await page.locator('.modal-head').first().waitFor();
    await page.waitForTimeout(350);
    const r = await page.evaluate(() => {
      const head = document.querySelector('.modal-head') as HTMLElement;
      const mosaic = document.querySelector('.modal-head > .modal-mosaic') as HTMLElement | null;
      return {
        headHeight: Math.round(head.getBoundingClientRect().height),
        mask: mosaic ? getComputedStyle(mosaic).maskImage : '',
      };
    });
    console.log(label, r.headHeight, r.mask.slice(0, 80));
    return r;
  };

  await page.getByRole('button', { name: 'Delete suite' }).click();
  const destructive = await band('DELETE');
  await page.keyboard.press('Escape');
  await page.waitForTimeout(300);

  await page.getByRole('button', { name: 'New test suite' }).click();
  const form = await band('NEW   ');

  // The headers genuinely differ, which is what made the bug visible.
  expect(destructive.headHeight).not.toBe(form.headHeight);
  // But the decoration must be masked from the header token, not from that height.
  // getComputedStyle resolves var(), so the token name is not visible here — what
  // matters is that both resolve identically and that no percentage survives.
  expect(form.mask).toBe(destructive.mask);
  expect(form.mask).not.toMatch(/\d+(\.\d+)?%/);
  // 48% of the 64px header token, pinned: the band must not track the taller header.
  expect(form.mask).toContain('64px');
});

/* ── F1: the button press ───────────────────────────────────────────────── */

test('pressing a button scales it rather than doing nothing', async ({ page }) => {
  const btn = page.locator('.btn').first();
  // The first .btn sits below the fold; page.mouse works in viewport coordinates, so an
  // unscrolled box silently misses the element and :active never applies.
  await btn.scrollIntoViewIfNeeded();
  const before = await btn.evaluate((el) => getComputedStyle(el).transform);
  expect(before === 'none' || before === 'matrix(1, 0, 0, 1, 0, 0)').toBe(true);

  const box = await btn.boundingBox();
  expect(box).not.toBeNull();
  await page.mouse.move(box!.x + box!.width / 2, box!.y + box!.height / 2);
  await page.mouse.down();
  const active = await btn.evaluate((el) => el.matches(':active'));
  // The press transitions over 150ms; sampling immediately reads the identity start
  // value, not the scale. Wait past the transition and assert what it settles to.
  await page.waitForTimeout(250);
  const pressed = await btn.evaluate((el) => getComputedStyle(el).transform);
  await page.mouse.up();

  expect(active, 'the mouse press never reached the button').toBe(true);
  // scale(.97) => matrix(0.97, 0, 0, 0.97, 0, 0)
  expect(pressed).toBe('matrix(0.97, 0, 0, 0.97, 0, 0)');
});

/* ── F4: a loading button must not change size (DESIGN.md:174) ───────────── */

test('the loading spinner never changes the button box', async ({ page }) => {
  const btn = page.locator('#run .run-btn');
  await expect(btn).toBeVisible();

  const idle = await btn.boundingBox();
  expect(idle).not.toBeNull();
  await btn.click();
  await page.waitForTimeout(400);           // into the busy state
  const busy = await btn.boundingBox();
  expect(busy).not.toBeNull();

  expect(Math.abs(busy!.width - idle!.width)).toBeLessThan(1);
  expect(Math.abs(busy!.height - idle!.height)).toBeLessThan(1);
});

test('the spinner is centred on the button it belongs to', async ({ page }) => {
  const btn = page.locator('#run .run-btn');
  await btn.click();
  await page.waitForTimeout(400);
  const offset = await page.evaluate(() => {
    const b = document.querySelector('#run .run-btn') as HTMLElement;
    const s = b.querySelector('.sea') as HTMLElement | null;
    if (!s) return -1;
    const br = b.getBoundingClientRect(), sr = s.getBoundingClientRect();
    return Math.abs((sr.left + sr.width / 2) - (br.left + br.width / 2));
  });
  expect(offset).toBeLessThan(2);
});

/* ── F5: asymmetric label fade ──────────────────────────────────────────── */

test('the Run label fades faster on the way out than on the way in', async ({ page }) => {
  const btn = page.locator('#run .run-btn');
  const idle = await btn.evaluate((el) => getComputedStyle(el.querySelector('.label')!).transitionDuration);
  await btn.click();
  await page.waitForTimeout(300);
  const busy = await btn.evaluate((el) => getComputedStyle(el.querySelector('.label')!).transitionDuration);

  expect(idle).toBe('0.2s');
  expect(busy).toBe('0.4s');
});

/* ── responsive: DESIGN.md:115 requires 375px without page overflow ─────── */

test('no horizontal page overflow at 375px', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 800 });
  await page.waitForTimeout(150);
  const { scroll, client } = await page.evaluate(() => ({
    scroll: document.documentElement.scrollWidth,
    client: document.documentElement.clientWidth,
  }));
  expect(scroll).toBeLessThanOrEqual(client + 1);
});

test('card-mode table headers keep one line at 375px', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 800 });
  await page.waitForTimeout(150);
  const headers = await page.$$eval('.data-table thead th', cells =>
    cells.map(cell => ({ label: cell.textContent.trim(), height: cell.getBoundingClientRect().height })));
  expect(headers.length).toBeGreaterThan(0);
  // 44px is the touch-sized sort control; a wrapped label pushes past it.
  for (const { label, height } of headers) expect(height, label).toBeLessThanOrEqual(48);
});

/* ── reduced motion: mosaic must not animate, and must not burn frames ──── */

test.describe('reduced motion', () => {
  test.use({ reducedMotion: 'reduce' });

  test('the mosaic is not animating', async ({ page }) => {
    await page.getByRole('button', { name: 'New test suite' }).click();
    await page.locator('.modal').first().waitFor();
    const cell = page.locator('.modal-mosaic-cell').first();
    await expect(cell).toBeVisible();
    const name = await cell.evaluate((el) => getComputedStyle(el).animationName);
    expect(name).toBe('none');
  });
});

/* ── tokens must resolve in both themes ─────────────────────────────────── */

test('core tokens resolve in dark and light', async ({ page }) => {
  // The tokens carry both themes through light-dark(), so reading the raw custom
  // property returns the expression, not a colour. Assert the painted value
  // instead — that is what the reader actually sees.
  const read = () => page.evaluate(() => {
    const s = getComputedStyle(document.body);
    return {
      scheme: s.colorScheme,
      bg: s.backgroundColor,
      fg: getComputedStyle(document.querySelector('.page-title')!).color,
    };
  });

  await page.evaluate(() => document.body.removeAttribute('data-theme'));
  const dark = await read();
  expect(dark.scheme).toBe('dark');
  expect(dark.bg).toBe('oklch(0.19125 0 none)');     // --ubg dark, #141414
  expect(dark.fg).toBe('oklch(0.96115 0 none)');  // --ufg dark, #f2f2f2

  await page.evaluate(() => document.body.setAttribute('data-theme', 'light'));
  const light = await read();
  expect(light.scheme).toBe('light');
  expect(light.bg).toBe('oklch(0.9881 0 none)');             // --ubg light, #fbfbfb

  expect(light.bg).not.toBe(dark.bg);
});

for (const theme of ['light', 'dark']) {
  test(`chip and drag-over labels meet 4.5:1 contrast in ${theme}`, async ({ page }) => {
    await page.getByRole('button', { name: `${theme === 'light' ? 'Light' : 'Dark'} theme` }).click();
    const drop = page.locator('.gf-drop').first();
    const dataTransfer = await page.evaluateHandle(() => {
      const transfer = new DataTransfer();
      transfer.items.add(new File(['sample'], 'sample.pdf'));
      return transfer;
    });
    await drop.dispatchEvent('dragover', { dataTransfer });
    await expect(drop).toHaveClass(/\bover\b/);
    await drop.evaluate(el => Promise.all(el.getAnimations().map(animation => animation.finished)));
    await expect(page.locator('#chips .chip')).toHaveCount(4);

    const ratios = await page.locator('#chips .chip, .gf-drop.over .sub').evaluateAll((labels) => {
      const sample = document.createElement('span');
      document.body.append(sample);
      const luminance = (color: string) => {
        sample.style.color = `color(from ${color} srgb r g b)`;
        const rgb = getComputedStyle(sample).color.match(/-?\d*\.?\d+(?:e[+-]?\d+)?/gi)!.map(Number);
        return rgb.slice(0, 3).reduce((sum, value, channel) => {
          const clamped = Math.min(1, Math.max(0, value));
          const linear = clamped <= 0.04045 ? clamped / 12.92 : ((clamped + 0.055) / 1.055) ** 2.4;
          return sum + linear * [0.2126, 0.7152, 0.0722][channel]!;
        }, 0);
      };
      const ratios = labels.map((label) => {
        const surface = label.closest('.gf-drop') ?? label;
        const fg = luminance(getComputedStyle(label).color);
        const bg = luminance(getComputedStyle(surface).backgroundColor);
        return { label: label.textContent?.trim(), ratio: (Math.max(fg, bg) + 0.05) / (Math.min(fg, bg) + 0.05) };
      });
      sample.remove();
      return ratios;
    });
    expect(ratios).toHaveLength(5);
    for (const { label, ratio } of ratios) expect.soft(ratio, label).toBeGreaterThanOrEqual(4.5);
  });
}

test('both theme buttons show hover feedback and keep a distinct selected state', async ({ page }) => {
  const selected = page.getByRole('button', { name: 'Dark theme', pressed: true });
  const unselected = page.getByRole('button', { name: 'Light theme', pressed: false });
  const background = (button: typeof selected) => button.evaluate(el => getComputedStyle(el).backgroundColor);
  const selectedRest = await background(selected);
  const unselectedRest = await background(unselected);
  expect(selectedRest).not.toBe(unselectedRest);
  await selected.hover();
  await expect.poll(() => background(selected)).not.toBe(selectedRest);
  await unselected.hover();
  await expect.poll(() => background(unselected)).not.toBe(unselectedRest);
});

test('compact completed markers fit while standard markers keep the check', async ({ page }) => {
  const compact = page.getByRole('list', { name: 'Compact roadmap items, sample events' });
  const standard = page.getByRole('list', { name: 'Horizontal timeline, sample events', exact: true });
  await expect(compact.locator('.timeline-marker').first()).toBeVisible();
  await expect(compact.locator('.timeline-marker .lni-check:visible')).toHaveCount(0);
  await expect(standard.locator('.timeline-marker .lni-check').first()).toBeVisible();
});

test('horizontal completion markers respect semantic tone', async ({ page }) => {
  const semantic = page.getByRole('list', { name: 'Compact horizontal milestones, sample events' });
  const standard = page.getByRole('list', { name: 'Horizontal timeline, sample events', exact: true });
  const marker = '.timeline-item[data-state="complete"] .timeline-marker';
  const tone = (list: typeof semantic) => list.locator(marker).first().evaluate(el => getComputedStyle(el).borderTopColor);
  const semanticColor = await tone(page.getByRole('list', { name: 'Evaluation status log, sample events' }));
  expect(await tone(semantic)).toBe(semanticColor);
  expect(await tone(standard)).not.toBe(semanticColor);
});

test('checkbox groups can opt out of card styling', async ({ page }) => {
  await expect(page.locator('.gf-check-cards .ctl').first()).toHaveCSS('border-top-width', '1px');
  await page.goto('/e2e/harness.html');
  const row = page.locator('#plain-checkboxes .ctl');
  await expect(row).toHaveCSS('border-top-width', '0px');
  await expect(row).toHaveCSS('padding-top', '0px');
  await page.getByRole('checkbox', { name: 'Plain checkbox' }).check();
  await expect(row).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
});

/* ── press states on the boolean controls (DESIGN.md:154) ───────────────── */

test('pressing a checkbox label presses the checkbox', async ({ page }) => {
  const row = page.locator('.ctl[data-type="check"]:not([data-disabled="true"])').first();
  const label = row.locator('.label');
  await label.scrollIntoViewIfNeeded();
  const box = await label.boundingBox();
  expect(box).not.toBeNull();

  await page.mouse.move(box!.x + box!.width / 2, box!.y + box!.height / 2);
  await page.mouse.down();
  await page.waitForTimeout(250);
  const pressed = await row.locator('.gf-control').evaluate((el) => getComputedStyle(el).transform);
  await page.mouse.up();

  expect(pressed).toBe('matrix(0.95, 0, 0, 0.95, 0, 0)');
});

/* ── SwitchCard outside its grid ────────────────────────────────────────── */

test('a SwitchCard outside .switch-card-grid keeps its padding and gap', async ({ page }) => {
  await page.goto('/e2e/harness.html');
  const card = page.locator('#switch-card .switch-card');
  await expect(card).toBeVisible();

  const spacing = await card.evaluate((el) => {
    const s = getComputedStyle(el);
    return { padding: s.paddingInlineStart, gap: s.columnGap, radius: s.borderStartStartRadius };
  });
  expect(spacing).toEqual({ padding: '8px', gap: '8px', radius: '0px' });
});

/* ── reduced motion keeps the state and drops the movement (DESIGN.md:80) ── */

test.describe('with reduced motion', () => {
  test.use({ reducedMotion: 'reduce' });

  test('an open dropdown still flips its chevron', async ({ page }) => {
    const trigger = page.locator('.dd-trigger').first();
    await trigger.click();
    await expect(trigger).toHaveAttribute('aria-expanded', 'true');

    const a = await trigger.locator('.icon').evaluate((el) => new DOMMatrix(getComputedStyle(el).transform).a);
    expect(a).toBeCloseTo(-1);
  });

  test('a dialog fades in without sliding', async ({ page }) => {
    await page.getByRole('button', { name: 'New test suite' }).click();
    const animation = await page.locator('.gf-modal').evaluate((el) => getComputedStyle(el).animationName);
    expect(animation).toBe('modal-fade');
  });
});
