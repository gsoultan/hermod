import { test, expect, type Page } from '@playwright/test';
import { expectScrollsToEnd } from './support/scroll';

/**
 * Regression guard: the "Last run" list beside a scheduled flow's canvas must
 * scroll to its last step.
 *
 * The panel sat in the Build tab's panel, a flex item with flex: 1 and no
 * min-height. A flex item will not shrink below its content unless told to,
 * so with a run of 26 steps the tab panel grew to the full height of the
 * list, the panel's scroll area grew with it and never overflowed, and the
 * canvas frame's overflow: hidden cut the list off half way through a row.
 * Nothing scrolled, and every step past the frame was out of reach. The
 * phone's sheet over the canvas foot had the same shape.
 *
 * The API and the status feed are answered here rather than by the stack: the
 * bug is pure layout, and a run longer than the screen is easier to state
 * than to produce. The assertions measure the rendered scroll areas.
 */

// Longer than any of these screens can show at once. 26 used to be, until the
// flow's tabs moved into its header row and gave the panel a row more height:
// then 26 exactly fit at 1440x900, nothing overflowed, and there was no scroll
// to check.
const STEPS = 40;
const SKIPPED = 7;
const STARTED = Date.UTC(2026, 11, 3, 3, 4, 0);

const WORKFLOW = {
  id: 'wf-run-scroll',
  name: 'Run panel scroll',
  active: true,
  vhost: 'default',
  nodes: Array.from({ length: STEPS }, (_, i) => ({
    id: `n${i}`,
    type: i === 0 ? 'source' : 'transformation',
    config: { label: `step_${String(i + 1).padStart(2, '0')}` },
    x: i * 260,
    y: 100,
  })),
  edges: Array.from({ length: STEPS - 1 }, (_, i) => ({ id: `e${i}`, source_id: `n${i}`, target_id: `n${i + 1}` })),
};

const RUN = {
  run_id: 'run-1',
  started_at: STARTED,
  finished_at: STARTED + 20_800,
  status: 'succeeded',
  steps: Object.fromEntries(WORKFLOW.nodes.map((n, i) => [
    n.id,
    i < STEPS - SKIPPED
      ? { state: 'done', started_at: STARTED + i * 1000, duration_ms: 400 + i }
      : { state: 'skipped', duration_ms: 0 },
  ])),
};

const answer = (url: string): unknown => {
  const path = new URL(url).pathname;
  // No changes missing: the endpoint answers 204, which an empty body stands for.
  if (path.endsWith('/changes-missing')) return null;
  if (path === '/api/config/status') return { configured: true, user_setup: true };
  if (path === '/api/me') return { id: 'u1', username: 'admin', role: 'Administrator', vhosts: [] };
  if (path === `/api/workflows/${WORKFLOW.id}`) return WORKFLOW;
  if (path === `/api/workflows/${WORKFLOW.id}/schedule`) {
    const next = new Date(Date.now() + 3_600_000).toISOString();
    return { schedules: [{ node_id: 'n0', schedule: '0 * * * *', next_runs: [next, next] }], now: new Date().toISOString() };
  }
  return [];
};

const openFlow = async (page: Page) => {
  await page.route('**/api/**', (route) => route.fulfill({ json: answer(route.request().url()) }));
  await page.routeWebSocket(/\/api\/ws\//, (ws) => {
    if (!ws.url().includes('/api/ws/status')) return;
    const frame = () => ws.send(JSON.stringify({
      workflow_id: WORKFLOW.id, engine_status: 'running', sampled_at: Date.now(), run: RUN,
    }));
    frame();
    const timer = setInterval(frame, 1000);
    ws.onClose(() => clearInterval(timer));
  });
  await page.goto(`/workflows/${WORKFLOW.id}`);
};

const LAST = `step_${STEPS}`;

for (const vp of [
  { name: 'desktop', width: 1440, height: 900 },
  { name: 'laptop', width: 1280, height: 720 },
]) {
  test.describe(`last run panel on ${vp.name}`, () => {
    test.use({ viewport: { width: vp.width, height: vp.height } });

    test('the list of steps scrolls to the last one', async ({ page }) => {
      await openFlow(page);
      const panel = page.getByTestId('run-panel');
      await expect(panel).toBeVisible();
      await expect(panel.getByText(`${STEPS - SKIPPED} of ${STEPS} done`, { exact: false })).toBeVisible();
      // The panel ends inside the screen, not past it.
      const box = (await panel.boundingBox())!;
      expect(box.y + box.height).toBeLessThanOrEqual(vp.height);
      await expectScrollsToEnd(page, panel, panel.getByText(LAST, { exact: true }));
    });
  });
}

test.describe('last run sheet on a phone', () => {
  test.use({ viewport: { width: 390, height: 844 } });

  test('the open sheet scrolls to the last step', async ({ page }) => {
    await openFlow(page);
    const sheet = page.getByTestId('run-sheet');
    await expect(sheet).toBeVisible();
    await sheet.getByRole('button', { expanded: false }).click();
    const box = (await sheet.boundingBox())!;
    expect(box.y + box.height).toBeLessThanOrEqual(844);
    await expectScrollsToEnd(page, sheet, sheet.getByText(LAST, { exact: true }));
  });
});
