import { test, expect, type Page } from '@playwright/test';

/**
 * On a streaming flow's page each step says whether records are passing
 * through it: Active, with a green edge, or Idle.
 *
 * A running webhook flow drew one blue moving line into its Condition and
 * nothing else: the steps looked the same whether they were working or not,
 * and the only way to tell was to read the 0/s on the lines. This is that
 * flow, records reaching the Condition and none passing it, answered by a
 * mocked API and status feed so the state on screen is known.
 *
 * HERMOD_SHOTS_DIR, when set, is where it saves screenshots on a desktop and a
 * phone, in light and dark.
 */

const shots = process.env.HERMOD_SHOTS_DIR;

const WORKFLOW = {
  id: 'wf-step-state',
  name: 'Mulford replication',
  active: true,
  status: 'running',
  vhost: 'default',
  nodes: [
    { id: 'src', type: 'source', ref_id: 'src-1', config: { label: 'WEBHOOK - Mulford Replication Sales Agent', type: 'webhook' }, x: 0, y: 100 },
    { id: 'cond', type: 'condition', config: { label: 'Has Table' }, x: 320, y: 100 },
    { id: 'sql', type: 'transformation', config: { label: 'Apply · Exec', transType: 'execute_sql' }, x: 640, y: 100 },
    { id: 'log', type: 'sink', ref_id: 'snk-1', config: { label: 'LOG - Mulford Replication Sales Agent', type: 'stdout' }, x: 960, y: 100 },
  ],
  edges: [
    { id: 'e1', source_id: 'src', target_id: 'cond' },
    { id: 'e2', source_id: 'cond', target_id: 'sql' },
    { id: 'e3', source_id: 'sql', target_id: 'log' },
  ],
};

const answer = (url: string): unknown => {
  const path = new URL(url).pathname;
  if (path.endsWith('/changes-missing')) return null;
  if (path === '/api/config/status') return { configured: true, user_setup: true };
  if (path === '/api/me') return { id: 'u1', username: 'admin', role: 'Administrator', vhosts: [] };
  if (path === `/api/workflows/${WORKFLOW.id}`) return WORKFLOW;
  if (path === `/api/workflows/${WORKFLOW.id}/schedule`) return { schedules: [], now: new Date().toISOString() };
  return [];
};

const openFlow = async (page: Page) => {
  await page.route('**/api/**', (route) => route.fulfill({ json: answer(route.request().url()) }));
  await page.routeWebSocket(/\/api\/ws\//, (ws) => {
    if (!ws.url().includes('/api/ws/status')) return;
    let received = 32_622;
    const frame = () => {
      // A record every two seconds reaches the Condition; none passes it.
      received += 1;
      ws.send(JSON.stringify({
        workflow_id: WORKFLOW.id,
        engine_status: 'running',
        source_status: 'running',
        sink_statuses: { 'snk-1': 'running' },
        sampled_at: Date.now(),
        edge_counts: { e1: received, e2: 10_604, e3: 10_604 },
        node_metrics: { src: received, cond: received, sql: 10_604, log: 10_604 },
        node_samples: {
          src: { id: '4496a6f9-4db7-46a1-9c2e-0f1d2a3b4c5d' },
          cond: { id: '4496a6f9-4db7-46a1-9c2e-0f1d2a3b4c5d' },
          sql: { Id: '1', LastBeat: '2026-12-11T17:40:02Z' },
          log: { Id: '1', LastBeat: '2026-12-11T17:40:02Z' },
        },
      }));
    };
    frame();
    const timer = setInterval(frame, 500);
    ws.onClose(() => clearInterval(timer));
  });
  await page.goto(`/workflows/${WORKFLOW.id}`);
};

const card = (page: Page, title: string) => page.locator('.hermod-step', { hasText: title }).first();

for (const vp of [
  { name: 'desktop', width: 1440, height: 900 },
  { name: 'phone', width: 390, height: 844 },
]) {
  test.describe(`step state on a ${vp.name}`, () => {
    test.use({ viewport: { width: vp.width, height: vp.height }, deviceScaleFactor: shots ? 2 : 1 });

    test('steps records pass through say Active, the rest Idle', async ({ page }) => {
      await openFlow(page);
      await expect(page.getByTestId('flow-live-note')).toHaveAttribute('data-state', 'live');
      await expect(card(page, 'Has Table')).toHaveAttribute('data-live', 'active');
      await expect(card(page, 'WEBHOOK - Mulford')).toHaveAttribute('data-live', 'active');
      await expect(card(page, 'Apply · Exec')).toHaveAttribute('data-live', 'idle');
      await expect(card(page, 'LOG - Mulford')).toHaveAttribute('data-live', 'idle');
      await expect(card(page, 'Has Table').getByRole('note', { name: 'Step state: Active' })).toBeVisible();
      await expect(card(page, 'Apply · Exec').getByRole('note', { name: 'Step state: Idle' })).toBeVisible();

      if (!shots) return;
      for (const scheme of ['light', 'dark'] as const) {
        await page.evaluate((s) => document.documentElement.setAttribute('data-mantine-color-scheme', s), scheme);
        await page.waitForTimeout(300);
        await page.screenshot({ path: `${shots}/step-state-${vp.name}-${scheme}.png` });
      }
    });
  });
}
