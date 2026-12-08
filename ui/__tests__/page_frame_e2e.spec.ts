import { test, expect, type Page } from '@playwright/test';
import { login, apiRequest } from './support/auth';

/**
 * Layout that jsdom cannot see. Every page but a flow's starts at the same
 * edge (before, each set its own width or none, and no two lined up), and a
 * long flow or connection name is readable in its table (before, a long route
 * or address kept its width and the name was cut to "Mu…").
 */
test.use({ viewport: { width: 1440, height: 900 } });

const NAME = 'Mulford Password Reset Reminder Notifications';
const SOURCE = 'SQL - Mulford Lead Unfulfilled Reminder';
let ids: { wf?: string; src?: string; snk?: string } = {};

async function post(page: Page, path: string, body: unknown): Promise<any> {
  const res = await apiRequest(page, path, { method: 'POST', body });
  if (res.status >= 400) throw new Error(`fixture setup failed: POST ${path} -> ${res.status} ${res.body}`);
  return JSON.parse(res.body);
}

test.beforeEach(async ({ page }) => {
  await login(page);
  const stamp = String(Date.now()).slice(-5);
  ids.src = (await post(page, '/api/sources', { name: `${SOURCE} ${stamp}`, type: 'webhook', vhost: 'default', active: true, config: { path: `/api/webhooks/frame-${stamp}` } })).id;
  ids.snk = (await post(page, '/api/sinks', { name: `LOG - Mulford Print Stdout ${stamp}`, type: 'stdout', vhost: 'default', config: {} })).id;
  ids.wf = (await post(page, '/api/workflows', {
    name: `${NAME} ${stamp}`, vhost: 'default', active: false,
    nodes: [
      { id: 'a', type: 'source', ref_id: ids.src, x: 40, y: 150, config: { label: 'In' } },
      { id: 'b', type: 'sink', ref_id: ids.snk, x: 400, y: 150, config: { label: 'Out' } },
    ],
    edges: [{ id: 'e', source_id: 'a', target_id: 'b', config: { label: '' } }],
  })).id;
});

test.afterEach(async ({ page }) => {
  await apiRequest(page, `/api/workflows/${ids.wf}`, { method: 'DELETE' }).catch(() => {});
  await apiRequest(page, `/api/sinks/${ids.snk}`, { method: 'DELETE' }).catch(() => {});
  await apiRequest(page, `/api/sources/${ids.src}`, { method: 'DELETE' }).catch(() => {});
});

async function notCut(page: Page, text: RegExp) {
  const el = page.locator('.hermod-table .hermod-name').filter({ hasText: text }).first();
  await expect(el).toBeVisible({ timeout: 20000 });
  expect(await el.evaluate((e) => e.scrollWidth > e.clientWidth + 1), `${text} is cut with "…"`).toBe(false);
}

test('a long flow name is shown whole in the Flows table', async ({ page }) => {
  await page.goto('/workflows');
  await notCut(page, new RegExp(NAME));
});

test('a long connection name is shown whole in the Connections table', async ({ page }) => {
  await page.goto('/connections');
  await notCut(page, new RegExp(SOURCE));
});

test('every page but a flow\'s starts its title at the same edge', async ({ page }) => {
  const edges: Record<string, number> = {};
  for (const path of ['/', '/workflows', '/connections', '/activity', '/settings', '/users', '/workers', '/updates', '/profile']) {
    await page.goto(path);
    const h = page.locator('main h1').first();
    await expect(h).toBeVisible({ timeout: 20000 });
    edges[path] = Math.round((await h.boundingBox())!.x);
  }
  expect(new Set(Object.values(edges)).size, JSON.stringify(edges)).toBe(1);
});
