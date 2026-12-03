import { expect, type Locator, type Page } from '@playwright/test';

/**
 * Asserts a long list in `container` really scrolls, and that once scrolled
 * its last item is shown whole — not cut off by the list's own frame or by any
 * ancestor that hides its overflow.
 *
 * The failure this catches looks fine in a quick glance: the list renders,
 * the first rows are there, and the bottom row is half drawn at the edge of a
 * card. What went wrong is always one of two things — a flex item without
 * min-height: 0 that grew to its content, or a percentage height with nothing
 * to resolve against — and either way the scroll area is as tall as the list,
 * so it has nothing to scroll and a clipping ancestor takes the rest.
 * Measuring the rendered boxes catches both without naming the CSS.
 */
export async function expectScrollsToEnd(page: Page, container: Locator, last: Locator): Promise<void> {
  const viewport = container.locator('.mantine-ScrollArea-viewport').first();
  await expect(viewport, 'the list is not inside a scroll area').toBeVisible();

  const sizes = await viewport.evaluate((el) => ({ client: el.clientHeight, scroll: el.scrollHeight }));
  expect(sizes.scroll, 'the list does not overflow its scroll area: it grew to its content instead').toBeGreaterThan(sizes.client);

  await viewport.evaluate((el) => { el.scrollTop = el.scrollHeight; });
  await expect.poll(() => viewport.evaluate((el) => el.scrollTop), { message: 'the scroll area did not scroll' }).toBeGreaterThan(0);

  await expect(last).toBeVisible();
  const clipped = await last.evaluate((el) => {
    const r = el.getBoundingClientRect();
    const out: string[] = [];
    if (r.bottom > window.innerHeight + 0.5) out.push(`window (${Math.round(r.bottom)} > ${window.innerHeight})`);
    for (let a = el.parentElement; a; a = a.parentElement) {
      const s = getComputedStyle(a);
      if (s.overflowY === 'visible' && s.overflowX === 'visible') continue;
      const b = a.getBoundingClientRect();
      if (r.bottom > b.bottom + 0.5 || r.top < b.top - 0.5) {
        const cls = typeof a.className === 'string' ? a.className.split(/\s+/).slice(0, 2).join('.') : '';
        out.push(`${a.tagName.toLowerCase()}${cls ? '.' + cls : ''} (${Math.round(r.top)}–${Math.round(r.bottom)} outside ${Math.round(b.top)}–${Math.round(b.bottom)})`);
      }
    }
    return out;
  });
  expect(clipped, 'the last item is cut off by').toEqual([]);
}
