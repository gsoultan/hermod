import { test, expect, type Page } from '@playwright/test';
import { login, apiRequest } from './support/auth';

/**
 * A sink that continues after its write, as the editor shows it.
 *
 * A WhatsApp send through panmail continues: its answer goes to a database on
 * Written and to a console on Failed. The canvas must show both outputs, the
 * send's "After the write" step must show Continue on with the default answer
 * field, and a sink that cannot continue must not offer the switch.
 */

const created: { kind: string; id: string }[] = [];

test.afterEach(async ({ page }) => {
  for (const { kind, id } of created.splice(0).reverse()) {
    await apiRequest(page, `/api/${kind}/${id}`, { method: 'DELETE' }).catch(() => {});
  }
});

async function post(page: Page, kind: string, body: unknown): Promise<any> {
  const res = await apiRequest(page, `/api/${kind}`, { method: 'POST', body });
  if (res.status >= 400) {
    throw new Error(`fixture setup failed: POST /api/${kind} -> ${res.status} ${res.body}`);
  }
  const out = JSON.parse(res.body);
  created.push({ kind, id: out.id });
  return out;
}

test.describe('sink chaining', () => {
  test.beforeEach(async ({ page }) => {
    page.on('pageerror', (err) => {
      throw new Error(`uncaught page error: ${err.message}`);
    });
    await login(page);
  });

  test('a continuing send shows its outputs and its answer fields', async ({ page }) => {
    test.setTimeout(120000);
    const stamp = Date.now();
    const source = await post(page, 'sources', {
      name: `sc-src-${stamp}`, type: 'webhook', vhost: 'default', active: true,
      config: { path: `/sc-${stamp}` },
    });
    const wa = await post(page, 'sinks', {
      name: `sc-wa-${stamp}`, type: 'panmail', vhost: 'default',
      config: {
        channel: 'whatsapp', base_url: 'http://127.0.0.1:1', api_key: 'x', provider_id: 'p-1',
        whatsapp_template_id: 'order_ready', whatsapp_to: '{{.phone}}',
      },
    });
    const pg = await post(page, 'sinks', {
      name: `sc-db-${stamp}`, type: 'postgres', vhost: 'default',
      config: { connection_string: 'postgres://hermod:hermod@127.0.0.1:1/orders?sslmode=disable', table: 'sends' },
    });
    const out = await post(page, 'sinks', { name: `sc-console-${stamp}`, type: 'stdout', vhost: 'default', config: {} });

    const workflow = await post(page, 'workflows', {
      name: `sc-wf-${stamp}`, vhost: 'default', active: false,
      nodes: [
        { id: 'n-src', type: 'source', ref_id: source.id, x: 40, y: 200, config: { label: 'Orders webhook' } },
        { id: 'n-wa', type: 'sink', ref_id: wa.id, x: 360, y: 200, config: { label: 'WhatsApp', sequential: true } },
        { id: 'n-pg', type: 'sink', ref_id: pg.id, x: 720, y: 100, config: { label: 'Sends DB' } },
        { id: 'n-out', type: 'sink', ref_id: out.id, x: 720, y: 320, config: { label: 'Console' } },
      ],
      edges: [
        { id: 'e1', source_id: 'n-src', target_id: 'n-wa' },
        { id: 'e2', source_id: 'n-wa', target_id: 'n-pg', config: { label: 'success' } },
        { id: 'e3', source_id: 'n-wa', target_id: 'n-out', config: { label: 'error' } },
      ],
    });

    await page.goto(`/workflows/${workflow.id}/edit`);
    await page.waitForLoadState('networkidle');
    await expect(page.locator('.react-flow__node')).toHaveCount(4, { timeout: 30000 });

    const send = page.locator('[data-id="n-wa"]');
    await expect(send.getByText('Written')).toBeVisible({ timeout: 15000 });
    await expect(send.getByText('Failed')).toBeVisible();

    await send.dblclick();
    // Step 4 of the sink's settings.
    for (let i = 0; i < 3; i++) {
      await page.getByRole('button', { name: 'Next Step' }).click();
    }
    const section = page.getByTestId('sink-sequential');
    await expect(section).toBeVisible({ timeout: 20000 });
    await expect(section.getByRole('switch', { name: /continue after this write/i })).toBeChecked();
    await expect(section.getByPlaceholder('sent')).toBeVisible();
    await expect(section.getByText('sent.message_id')).toBeVisible();
    await expect(section.getByText('sent.deliveries')).toBeVisible();
    await section.screenshot({ path: 'test-results/sink-chaining-after-the-write.png' });
  });

  // Every sink can continue: one with no answer of its own passes on when and how
  // it was written.
  test('a sink with no answer of its own still offers the switch, with the common fields', async ({ page }) => {
    test.setTimeout(90000);
    const stamp = Date.now();
    const source = await post(page, 'sources', {
      name: `sc-src2-${stamp}`, type: 'webhook', vhost: 'default', active: true,
      config: { path: `/sc2-${stamp}` },
    });
    const out = await post(page, 'sinks', { name: `sc-console2-${stamp}`, type: 'stdout', vhost: 'default', config: {} });
    const workflow = await post(page, 'workflows', {
      name: `sc-wf2-${stamp}`, vhost: 'default', active: false,
      nodes: [
        { id: 'n-src', type: 'source', ref_id: source.id, x: 40, y: 200, config: { label: 'Orders webhook' } },
        { id: 'n-out', type: 'sink', ref_id: out.id, x: 400, y: 200, config: { label: 'Console' } },
      ],
      edges: [{ id: 'e1', source_id: 'n-src', target_id: 'n-out' }],
    });

    await page.goto(`/workflows/${workflow.id}/edit`);
    await page.waitForLoadState('networkidle');
    await page.locator('[data-id="n-out"]').dblclick();
    await expect(page.getByRole('dialog').or(page.locator('.mantine-Drawer-content')).first()).toBeVisible({ timeout: 20000 });
    for (let i = 0; i < 3; i++) {
      await page.getByRole('button', { name: 'Next Step' }).click();
    }
    const section = page.getByTestId('sink-sequential');
    await expect(section).toBeVisible({ timeout: 20000 });
    const toggle = section.getByRole('switch', { name: /continue after this write/i });
    await toggle.check({ force: true });
    await expect(toggle).toBeChecked();
    await expect(section.getByPlaceholder('answer')).toBeVisible();
    await expect(section.getByText('answer.written_at', { exact: true })).toBeVisible();
    await expect(section.getByText('answer.attempts', { exact: true })).toBeVisible();
  });
});
