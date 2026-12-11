import { test, expect, type Page } from '@playwright/test';
import { apiBaseURL } from '../../scripts/dev-ports';
import {
  api, apiRaw, Cleanup, createSink, createSource, createWorkflow, login, Receiver, stamp, startWorkflow,
} from './coverage/helpers';

/**
 * ZKTeco attendance clocks against a real Hermod.
 *
 * A clock is claimed on an agent's page with its Comm key, which the server
 * keeps and never shows again; its page opens with no punches yet. A clock in
 * ADMS (push) mode is received by a zkteco_adms source: its punches reach a
 * flow as attendance JSON, a clock no source lists is refused, and the
 * handshake never asks for templates. No clock is needed: the ADMS exchange
 * is plain HTTP, sent here the way a clock sends it.
 */

const cleanup = new Cleanup();
test.afterEach(async () => cleanup.run());
test.beforeEach(async ({ page }) => {
  page.on('pageerror', (err) => { throw new Error(`uncaught page error: ${err.message}`); });
  await login(page);
});

async function pick(page: Page, label: RegExp | string, option: RegExp | string) {
  await page.getByRole('combobox', { name: label }).click();
  await page.getByRole('option', { name: option }).first().click();
}

test('a clock is claimed with a Comm key that is never shown again', async ({ page }) => {
  const name = `zk-agent-${stamp()}`;
  const res = await api<{ agent: { id: string } }>(page, 'POST', '/api/vhosts/default/agents', { name });
  cleanup.add(() => apiRaw(page, 'DELETE', `/api/agents/${res.agent.id}`));

  await page.goto(`/agents/${res.agent.id}`);
  await page.getByRole('button', { name: 'Add device' }).click();
  const dialog = page.getByRole('dialog', { name: 'Add device' });
  await pick(page, /^kind/i, /ZKTeco/);
  await expect(dialog.getByText('No biometric data is read')).toBeVisible();
  await dialog.getByRole('textbox', { name: /^device id/i }).fill('zkteco:192.168.10.21:4370');
  await dialog.getByRole('textbox', { name: /^name/i }).fill('Front door');
  await dialog.getByRole('textbox', { name: /^address/i }).fill('192.168.10.21');
  await dialog.getByLabel(/^comm key/i).fill('246810');
  const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && r.url().includes(`/api/agents/${res.agent.id}`));
  await dialog.getByRole('button', { name: 'Save device' }).click();
  const body = await (await saved).text();
  expect(body).not.toContain('246810');
  expect(body).toContain('"comm_key_set":true');

  const got = await apiRaw(page, 'GET', `/api/agents/${res.agent.id}`);
  expect(got.body).not.toContain('246810');

  await page.getByRole('link', { name: /front door/i }).click();
  await expect(page.getByRole('heading', { name: 'Front door' })).toBeVisible();
  await expect(page.getByText(/no punches since hermod started/i)).toBeVisible();
});

test('punches a clock pushes over ADMS reach a flow as attendance JSON', async ({ page }) => {
  const receiver = new Receiver();
  const base = await receiver.start();
  cleanup.add(() => receiver.stop());
  const sn = `E2E${Date.now()}`;

  const source = await createSource(page, cleanup, {
    name: `zk-adms-${stamp()}`, type: 'zkteco_adms', config: { serials: sn, time_zone: 'Asia/Jakarta', names: 'true' },
  });
  const sink = await createSink(page, cleanup, {
    name: `zk-http-${stamp()}`, type: 'http', config: { url: `${base}/punches`, method: 'POST' },
  });
  const wf = await createWorkflow(page, cleanup, {
    name: `zk-wf-${stamp()}`,
    nodes: [
      { id: 'n-src', type: 'source', ref_id: source.id, x: 40, y: 120 },
      { id: 'n-snk', type: 'sink', ref_id: sink.id, x: 400, y: 120 },
    ],
    edges: [{ id: 'e1', source_id: 'n-src', target_id: 'n-snk' }],
  });
  await startWorkflow(page, wf.id);

  const clock = (path: string, init?: { method?: string; body?: string }) =>
    page.request.fetch(`${apiBaseURL()}${path}`, { method: init?.method ?? 'GET', data: init?.body, headers: { Cookie: '' } });

  await expect.poll(async () => (await clock(`/iclock/cdata?SN=${sn}&options=all`)).status(), { timeout: 20000 }).toBe(200);
  const options = await (await clock(`/iclock/cdata?SN=${sn}&options=all`)).text();
  expect(options).toContain(`GET OPTION FROM: ${sn}`);
  expect(options).not.toMatch(/FP|FACE|Photo/);

  expect(await (await clock(`/iclock/cdata?SN=${sn}&table=OPERLOG`, { method: 'POST', body: 'USER PIN=1024\tName=Siti Rahma\tPasswd=99\n' })).text()).toBe('OK: 1');
  expect(await (await clock(`/iclock/cdata?SN=${sn}&table=ATTLOG`, { method: 'POST', body: '1024\t2026-12-02 08:57:13\t0\t15\t0\n' })).text()).toBe('OK: 1');

  const [delivery] = await receiver.waitFor('/punches');
  expect(delivery, 'the punch never reached the sink').toBeTruthy();
  const msg = Array.isArray(delivery.body) ? delivery.body[0] : delivery.body;
  const punch = typeof msg?.data === 'object' ? msg.data : msg;
  expect(punch).toMatchObject({
    type: 'attendance', device_sn: sn, user_id: '1024', name: 'Siti Rahma', time: '2026-12-02T08:57:13+07:00',
    state: 'check_in', verify: 'face',
  });
  // The user's password (Passwd=99 above) must not travel with the punch.
  // Checked field by field: the serial number is built from Date.now(), which
  // has contained "99" since late 2026, so a search of the whole body failed
  // on every run.
  expect(Object.values(punch as Record<string, unknown>)).not.toContain('99');
  expect(JSON.stringify(delivery.body)).not.toMatch(/passw/i);

  expect((await clock(`/iclock/cdata?SN=NOBODY${sn}&table=ATTLOG`, { method: 'POST', body: '1\t2026-12-02 08:00:00\t0\t1\n' })).status()).toBe(404);
});

test('the ADMS source is added from the Sources form', async ({ page }) => {
  const next = page.getByRole('button', { name: 'Next Step' });
  await page.goto('/sources/new');
  await page.getByRole('textbox', { name: 'Name' }).fill(`zk-form-${stamp()}`);
  await page.getByRole('combobox', { name: 'Virtual host' }).click();
  await page.getByRole('option', { name: 'default', exact: true }).click();
  await pick(page, 'Type', 'ZKTeco clock (ADMS push)');
  await next.click();
  await expect(page.getByText('No biometric data is accepted')).toBeVisible();
  await expect(next, 'Next is open before a clock is listed').toBeDisabled();
  await page.getByRole('textbox', { name: /^serial numbers/i }).fill('CN8R2134500127');
  await page.getByRole('textbox', { name: /^allowed networks/i }).fill('192.168.10.0/24');

  const create = page.getByRole('button', { name: 'Create Source' });
  for (let i = 0; i < 5 && !(await create.isVisible().catch(() => false)); i++) {
    await expect(next).toBeEnabled();
    await next.click();
  }
  const saved = page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname === '/api/sources');
  await create.click();
  const res = await saved;
  expect(res.status(), await res.text()).toBeLessThan(300);
  const src = JSON.parse(await res.text());
  cleanup.add(() => apiRaw(page, 'DELETE', `/api/sources/${src.id}`));
  expect(src.type).toBe('zkteco_adms');
  expect(src.config).toMatchObject({ serials: 'CN8R2134500127', allow_from: '192.168.10.0/24' });
});
