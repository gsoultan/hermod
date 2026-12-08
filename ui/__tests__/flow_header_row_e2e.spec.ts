import { test, expect, type Page } from '@playwright/test';
import { login, apiRequest } from './support/auth';

/**
 * On a desktop a flow's tabs sit in its header row, beside the name, and the
 * canvas runs edge to edge under that one row, as the redesign drew it. The
 * build first kept the tabs on a second row of their own inside a card, which
 * cost the canvas a row and did not match the design. Layout is invisible to
 * jsdom, so this measures it in a real browser.
 */

let workflowId = '';
let sinkId = '';
let sourceId = '';

async function post(page: Page, path: string, body: unknown): Promise<any> {
  const res = await apiRequest(page, path, { method: 'POST', body });
  if (res.status >= 400) throw new Error(`fixture setup failed: POST ${path} -> ${res.status} ${res.body}`);
  return JSON.parse(res.body);
}

test.use({ viewport: { width: 1440, height: 900 } });

test.beforeEach(async ({ page }) => {
  await login(page);
  const stamp = Date.now();
  sourceId = (await post(page, '/api/sources', {
    name: `hdr-src-${stamp}`, type: 'webhook', vhost: 'default', active: true, config: { path: `/api/webhooks/hdr-${stamp}` },
  })).id;
  sinkId = (await post(page, '/api/sinks', { name: `hdr-snk-${stamp}`, type: 'stdout', vhost: 'default', config: {} })).id;
  workflowId = (await post(page, '/api/workflows', {
    name: `hdr-wf-${stamp}`, vhost: 'default', active: false,
    nodes: [
      { id: 'a', type: 'source', ref_id: sourceId, x: 40, y: 150, config: { label: 'In' } },
      { id: 'b', type: 'sink', ref_id: sinkId, x: 400, y: 150, config: { label: 'Out' } },
    ],
    edges: [{ id: 'e', source_id: 'a', target_id: 'b', config: { label: '' } }],
  })).id;
});

test.afterEach(async ({ page }) => {
  await apiRequest(page, `/api/workflows/${workflowId}`, { method: 'DELETE' }).catch(() => {});
  await apiRequest(page, `/api/sinks/${sinkId}`, { method: 'DELETE' }).catch(() => {});
  await apiRequest(page, `/api/sources/${sourceId}`, { method: 'DELETE' }).catch(() => {});
});

for (const [where, suffix] of [['view', ''], ['editor', '/edit']] as const) {
  test(`the ${where}'s tabs share the header row with the flow's name, and the canvas starts right under it`, async ({ page }) => {
    await page.goto(`/workflows/${workflowId}${suffix}`);
    // The way back: to the flows list from the view, to the view from the editor.
    const back = page.locator('.hermod-flow-header').getByRole('link').first();
    const tabs = page.getByRole('tablist');
    await expect(tabs).toBeVisible({ timeout: 20000 });
    const b = (await back.boundingBox())!;
    const t = (await tabs.boundingBox())!;
    // Same row: the tab strip's vertical middle falls within the back button.
    const mid = t.y + t.height / 2;
    expect(mid, `tabs at y=${Math.round(t.y)}, back button at y=${Math.round(b.y)}`).toBeGreaterThan(b.y);
    expect(mid).toBeLessThan(b.y + b.height);
    // ...and to its right, between the name and the actions.
    expect(t.x).toBeGreaterThan(b.x + b.width);

    const pane = page.locator('.react-flow').first();
    await expect(pane).toBeVisible();
    const c = (await pane.boundingBox())!;
    expect(c.y - (t.y + t.height), 'gap between the header row and the canvas').toBeLessThanOrEqual(2);
  });
}

test('the canvas controls rise above the Live logs panel when it opens, instead of covering its lines', async ({ page }) => {
  await page.goto(`/workflows/${workflowId}/edit`);
  const controls = page.getByRole('group', { name: 'Canvas controls' });
  await expect(controls).toBeVisible({ timeout: 20000 });
  await page.getByRole('button', { name: /Live logs/ }).first().click();
  const panel = page.locator('[aria-expanded="true"]').filter({ hasText: 'Live logs' }).locator('xpath=ancestor::div[contains(@class,"mantine-Paper-root")][1]');
  await expect(panel).toBeVisible();
  await page.waitForTimeout(400); // the panel and the controls animate their height
  const c = (await controls.boundingBox())!;
  const p = (await panel.boundingBox())!;
  expect(c.y + c.height, `controls end at ${Math.round(c.y + c.height)}, logs start at ${Math.round(p.y)}`).toBeLessThanOrEqual(p.y);
  // The minimap, bottom right, too.
  const m = (await page.locator('.react-flow__minimap').boundingBox())!;
  expect(m.y + m.height, `minimap ends at ${Math.round(m.y + m.height)}, logs start at ${Math.round(p.y)}`).toBeLessThanOrEqual(p.y);
});

/**
 * A long flow name used to take the room the tabs needed. The tab strip was the
 * only column allowed to shrink, so at 1440 the last tabs scrolled out of sight
 * and at 1024 in the view the strip shrank to nothing: no tab was left to click.
 * The name is what gives way now (cut off with "…", the full name on hover), and
 * when the row cannot hold the tabs at all they move to a row of their own.
 */
const LONG = 'Mulford Sales Synchronize to Warehouse, Finance Ledger and Customer Notifications (nightly full refresh)';
for (const width of [1440, 1280, 1024]) {
  for (const [where, suffix] of [['view', ''], ['editor', '/edit']] as const) {
    test(`a long name leaves every tab of the ${where} visible at ${width}px`, async ({ page }) => {
      const wf = JSON.parse((await apiRequest(page, `/api/workflows/${workflowId}`)).body);
      const put = await apiRequest(page, `/api/workflows/${workflowId}`, { method: 'PUT', body: { ...wf, name: LONG } });
      expect(put.status).toBeLessThan(400);
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/workflows/${workflowId}${suffix}`);
      const list = page.getByRole('tablist');
      await expect(list).toBeVisible({ timeout: 20000 });
      await page.waitForTimeout(300);

      const strip = await list.evaluate((el) => ({ scroll: el.scrollWidth, client: el.clientWidth }));
      expect(strip.scroll, 'the tab strip has tabs scrolled out of sight').toBeLessThanOrEqual(strip.client + 1);
      const tabs = await list.getByRole('tab').all();
      expect(tabs.length).toBeGreaterThan(2);
      for (const tab of tabs) {
        const r = (await tab.boundingBox())!;
        expect(r.width, `${await tab.innerText()} is squeezed`).toBeGreaterThan(30);
        expect(r.x + r.width).toBeLessThanOrEqual(width);
      }

      // The tabs overlap neither the name nor the actions.
      const header = page.locator('.hermod-flow-header');
      const name = (await header.locator(':scope > :first-child').boundingBox())!;
      const actions = (await header.locator(':scope > :last-child').boundingBox())!;
      const t = (await list.boundingBox())!;
      const sameRow = (a: { y: number; height: number }) => a.y < t.y + t.height && t.y < a.y + a.height;
      if (sameRow(name)) expect(t.x).toBeGreaterThanOrEqual(name.x + name.width);
      if (sameRow(actions)) expect(t.x + t.width).toBeLessThanOrEqual(actions.x);

      // The name is cut off, and the whole of it is still there to read.
      if (where === 'view') {
        const title = page.locator('.hermod-flow-title');
        await expect(title).toHaveAttribute('title', LONG);
        expect(await title.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(true);
      } else {
        await expect(page.locator('input.hermod-flow-name')).toHaveValue(LONG);
        await expect(page.locator('input.hermod-flow-name')).toHaveAttribute('title', LONG);
      }

      // The canvas still starts right under the header.
      const c = (await page.locator('.react-flow').first().boundingBox())!;
      const headerBottom = Math.max(t.y + t.height, name.y + name.height, actions.y + actions.height);
      expect(c.y - headerBottom).toBeLessThanOrEqual(20);
    });
  }
}

/**
 * The name was capped at 380px, and with the old "Promote to Production
 * Server" and "Run with input" buttons a 1440 screen showed just "M…", with
 * room to spare elsewhere in the row. A name of ordinary length is shown whole
 * now, on the one header row.
 */
for (const [where, suffix] of [['view', ''], ['editor', '/edit']] as const) {
  test(`the ${where} shows an ordinary flow name whole at 1440px`, async ({ page }) => {
    const wf = JSON.parse((await apiRequest(page, `/api/workflows/${workflowId}`)).body);
    wf.name = 'Mulford Replication Publisher Daily';
    await apiRequest(page, `/api/workflows/${workflowId}`, { method: 'PUT', body: wf });
    await page.goto(`/workflows/${workflowId}${suffix}`);
    const name = page.locator('.hermod-flow-title, .hermod-flow-name').first();
    await expect(name).toBeVisible({ timeout: 20000 });
    const cut = await name.evaluate((el) => el.scrollWidth > el.clientWidth + 1);
    expect(cut, 'the name is cut off with "…"').toBe(false);
    const n = (await name.boundingBox())!;
    const t = (await page.getByRole('tablist').boundingBox())!;
    expect(Math.abs((t.y + t.height / 2) - (n.y + n.height / 2)), 'name and tabs on one row').toBeLessThan(28);
  });
}

/**
 * The actions column was sized to fit whatever spanned the row under it, so a
 * tab with a long line (thirty trace ids, a log message) stretched the page
 * thousands of pixels to the right and took the header's buttons with it.
 */
test('a tab with long lines does not widen the page', async ({ page }) => {
  const traces = Array.from({ length: 12 }, (_, i) => ({
    message_id: `cron_d30794b5-175d-446c-85d6-18b184c69c${String(i).padStart(2, '0')}`,
    created_at: new Date(Date.now() - i * 60000).toISOString(),
    error_count: 0,
  }));
  await page.route(/\/api\/workflows\/[^/]+\/traces\?/, (r) => r.fulfill({ json: traces }));
  await page.goto(`/workflows/${workflowId}?tab=traces`);
  await expect(page.getByText(traces[0].message_id)).toBeVisible({ timeout: 20000 });
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(overflow, 'the page is wider than the window').toBeLessThanOrEqual(0);
  const edit = (await page.getByRole('link', { name: 'Edit flow' }).boundingBox())!;
  expect(edit.x + edit.width).toBeLessThanOrEqual(1440);
});
