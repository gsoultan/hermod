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
