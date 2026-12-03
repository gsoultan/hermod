import { test, expect, type Page } from '@playwright/test';

/**
 * Regression guard: Tidy up on a large branching flow.
 *
 * The layout runs in a web worker on dagre 0.8, which finds graphlib with
 * `require` and failing that on `window`. Vite 8 bundles it as ESM, so the
 * worker read `window.graphlib`, threw "window is not defined" and died, and
 * the editor's fallback set every step in one line 280px apart: a flow of
 * seventy steps became a single row tens of thousands of pixels long, with its
 * Conditions far off to the right. The worker now loads, and a long flow is
 * wrapped into rows.
 *
 * The API is answered here rather than by the stack: what is checked is where
 * the cards land, which a flow of this size states more easily than it is built.
 */

const TABLES = ['sales_order_items', 'sales_orders', 'delivery_order_items', 'delivery_orders', 'invoice_items', 'invoices', 'payments', 'credit_note_details', 'credit_notes'];

function syncFlow() {
  const nodes: unknown[] = [{ id: 'src', type: 'source', ref_id: 'cron-1', config: { label: 'CRON - Sales Synchronize' }, x: 0, y: 0 }];
  const edges: unknown[] = [];
  let prev = 'src';
  let n = 0;
  const edge = (source: string, target: string, handle?: string) =>
    edges.push({ id: `e${n++}`, source_id: source, target_id: target, ...(handle ? { source_handle: handle } : {}) });
  for (const op of ['delete', 'insert']) {
    for (const table of TABLES) {
      const key = `${op}_${table}`;
      nodes.push(
        { id: `${key}_sel`, type: 'transformation', config: { label: `${key} · Select`, transType: 'db_lookup' }, x: 0, y: 0 },
        { id: `${key}_has`, type: 'condition', config: { label: `${key} · Has Data` }, x: 0, y: 0 },
        { id: `${key}_exec`, type: 'transformation', config: { label: `${key} · Exec`, transType: 'execute_sql' }, x: 0, y: 0 },
      );
      edge(prev, `${key}_sel`);
      edge(`${key}_sel`, `${key}_has`);
      edge(`${key}_has`, `${key}_exec`, 'true');
      prev = `${key}_exec`;
    }
  }
  nodes.push({ id: 'log', type: 'sink', ref_id: 'stdout-1', config: { label: 'LOG - Print Stdout' }, x: 0, y: 0 });
  edge(prev, 'log');
  return { id: 'wf-tidy', name: 'Sales Synchronize', active: false, vhost: 'default', nodes, edges };
}

const WORKFLOW = syncFlow();

const answer = (url: string): unknown => {
  const path = new URL(url).pathname;
  if (path === '/api/config/status') return { configured: true, user_setup: true };
  if (path === '/api/me') return { id: 'u1', username: 'admin', role: 'Administrator', vhosts: [] };
  if (path === `/api/workflows/${WORKFLOW.id}`) return WORKFLOW;
  return [];
};

type Rect = { id: string; x: number; y: number; w: number; h: number };

/** Every card's box in flow coordinates, read from React Flow's transform. */
const cards = (page: Page) =>
  page.evaluate(() => {
    const viewport = document.querySelector('.react-flow__viewport') as HTMLElement;
    const zoom = new DOMMatrix(getComputedStyle(viewport).transform).a;
    return [...document.querySelectorAll<HTMLElement>('.react-flow__node')].map((el) => {
      const m = new DOMMatrix(getComputedStyle(el).transform);
      const r = el.getBoundingClientRect();
      return { id: el.dataset.id!, x: m.e, y: m.f, w: r.width / zoom, h: r.height / zoom };
    });
  });

const overlap = (a: Rect, b: Rect) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

const shots = process.env.TIDY_SHOTS;

test.use({ viewport: { width: 1440, height: 900 } });

test('Tidy up lays a large branching flow out in rows with no card on another', async ({ page }) => {
  test.setTimeout(120_000);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.route('**/api/**', (route) => route.fulfill({ json: answer(route.request().url()) }));

  for (const scheme of ['light', 'dark'] as const) {
    await page.goto('/');
    await page.evaluate((s) => localStorage.setItem('mantine-color-scheme-value', s), scheme);
    await page.goto(`/workflows/${WORKFLOW.id}/edit`);
    await expect(page.locator('.react-flow__node')).toHaveCount(WORKFLOW.nodes.length);
    await page.waitForTimeout(500);

    await page.getByRole('button', { name: 'Tidy up' }).click();
    await expect.poll(async () => new Set((await cards(page)).map((c) => Math.round(c.x))).size).toBeGreaterThan(5);
    await page.getByRole('button', { name: 'Fit' }).click();
    await page.waitForTimeout(800);

    const at = await cards(page);
    for (let i = 0; i < at.length; i++)
      for (let j = i + 1; j < at.length; j++) expect(overlap(at[i], at[j]), `${at[i].id} on ${at[j].id}`).toBe(false);

    const w = Math.max(...at.map((c) => c.x + c.w)) - Math.min(...at.map((c) => c.x));
    const h = Math.max(...at.map((c) => c.y + c.h)) - Math.min(...at.map((c) => c.y));
    expect(w / h, 'the flow is wrapped into rows, not one line').toBeLessThanOrEqual(3);

    // The fallback's signature: every step on one line, 280px apart.
    const pitch = at.map((c) => c.x).sort((a, b) => a - b);
    expect(pitch.every((x, i) => i === 0 || x - pitch[i - 1] === 280)).toBe(false);

    if (shots) await page.screenshot({ path: `${shots}/tidy-${scheme}.png` });
  }
  expect(errors.filter((e) => /window is not defined|graphlib/.test(e))).toEqual([]);
});
