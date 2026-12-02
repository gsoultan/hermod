import { test, expect, type Page } from '@playwright/test';
import { api, apiRaw, login, settle, stamp, watchErrors } from './coverage/helpers';

/**
 * hermod-agent in the app, against a real Hermod.
 *
 * An agent is added on the Agents tab of Connections and its token is shown
 * once; devices of every kind are claimed on its page and saved through the
 * server's own validation; and the Agent source and the Agent device sink are
 * picked from that agent in the Add forms and saved. No agent program runs
 * here, so the agent stays "Not connected yet": what is under test is the
 * settings the agent would be given.
 */

const created: string[] = [];
const createdConnectors: Array<{ kind: 'source' | 'sink'; id: string }> = [];

test.afterEach(async ({ page }) => {
  for (const c of createdConnectors.splice(0)) await apiRaw(page, 'DELETE', `/api/${c.kind}s/${c.id}`).catch(() => {});
  for (const id of created.splice(0)) await apiRaw(page, 'DELETE', `/api/agents/${id}`).catch(() => {});
});

test.beforeEach(async ({ page }) => {
  page.on('pageerror', (err) => { throw new Error(`uncaught page error: ${err.message}`); });
  await login(page);
});

async function pick(page: Page, scope: ReturnType<Page['getByRole']> | Page, label: RegExp | string, option: RegExp | string) {
  await scope.getByRole('combobox', { name: label }).click();
  await page.getByRole('option', { name: option }).first().click();
}

/** An agent with a scale that takes commands, as the API saves one. */
async function agentWithScale(page: Page, name: string) {
  const res = await api<{ agent: { id: string } }>(page, 'POST', '/api/vhosts/default/agents', { name });
  created.push(res.agent.id);
  await api(page, 'PUT', `/api/agents/${res.agent.id}`, {
    name,
    devices: [{
      device_id: 'tcp:scale', kind: 'tcp', name: 'scale', enabled: true,
      tcp: { address: '10.0.0.9:4001', mode: 'client' }, framing: { kind: 'line' },
      allow_commands: true, commands: [{ name: 'tare', payload: 'T\\r\\n' }, { name: 'set', payload: 'S {{target}}\\r\\n' }],
    }],
  });
  return res.agent.id;
}

async function walkToSave(page: Page, kind: 'source' | 'sink') {
  const next = page.getByRole('button', { name: 'Next Step' });
  const create = page.getByRole('button', { name: kind === 'source' ? 'Create Source' : 'Create Sink' });
  for (let i = 0; i < 5 && !(await create.isVisible().catch(() => false)); i++) {
    await expect(next).toBeEnabled();
    await next.click();
    await settle(page, 200);
  }
  const saved = page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname === `/api/${kind}s`);
  await create.click();
  const res = await saved;
  expect(res.status(), await res.text()).toBeLessThan(300);
  return JSON.parse(await res.text());
}

async function basics(page: Page, kind: 'source' | 'sink', name: string, typeLabel: string) {
  await page.goto(`/${kind}s/new`);
  await settle(page, 200);
  await page.getByRole('textbox', { name: 'Name' }).fill(name);
  await pick(page, page, 'Virtual host', /^default$/);
  await pick(page, page, 'Type', typeLabel);
  await page.getByRole('button', { name: 'Next Step' }).click();
  await expect(page.getByText('Loading config fields...')).toHaveCount(0, { timeout: 15000 });
}

test('an agent is added, its token shown once, and devices of every kind are claimed on its page', async ({ page }) => {
  test.setTimeout(120000);
  const watch = watchErrors(page);
  const name = `e2e-agent-${stamp()}`;

  await page.goto('/connections?tab=agents');
  await page.getByRole('button', { name: 'Add agent' }).click();
  const add = page.getByRole('dialog', { name: 'Add agent' });
  // With every virtual host shown, the dialog asks which one the agent joins.
  await expect(add.getByRole('textbox', { name: /^Name/ })).toBeVisible();
  if (await add.getByRole('combobox', { name: /^Virtual host/ }).count()) {
    await pick(page, add, /^Virtual host/, /^default$/);
  }
  await add.getByRole('textbox', { name: /^Name/ }).fill(name);
  const posted = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/api/vhosts/default/agents'));
  await add.getByRole('button', { name: 'Add agent' }).click();
  const body = JSON.parse(await (await posted).text());
  created.push(body.agent.id);
  await expect(add.getByText(body.token, { exact: true })).toBeVisible();
  expect(body.token).toMatch(/^hag_/);
  await expect(add.getByText(/hermod-agent -service install/)).toBeVisible();
  await add.getByRole('link', { name: `Open ${name}` }).click();

  await expect(page).toHaveURL(new RegExp(`/agents/${body.agent.id}$`));
  await expect(page.getByRole('heading', { name })).toBeVisible();
  await expect(page.getByText('Not connected yet')).toBeVisible();

  // A scale on the LAN, with a command it may be sent.
  await page.getByRole('button', { name: 'Add device' }).click();
  let form = page.getByRole('dialog', { name: 'Add device' });
  await form.getByRole('textbox', { name: /^Device ID/ }).fill('tcp:scale');
  await form.getByRole('textbox', { name: /^Name/ }).fill('scale');
  await form.getByRole('textbox', { name: /^Address/ }).fill('10.0.0.9:4001');
  await form.getByRole('switch', { name: 'Allow commands' }).check({ force: true });
  await form.getByRole('button', { name: 'Add a command' }).click();
  await form.getByRole('textbox', { name: 'Command 1 name' }).fill('tare');
  await form.getByRole('textbox', { name: 'Command 1 payload' }).fill('T\\r\\n');
  await form.getByRole('button', { name: 'Save device' }).click();
  await expect(form).toBeHidden();

  // UDP broadcast sensors, kept to one subnet.
  await page.getByRole('button', { name: 'Add device' }).click();
  form = page.getByRole('dialog', { name: 'Add device' });
  await pick(page, form, /^Kind/, /UDP/);
  await form.getByRole('textbox', { name: /^Device ID/ }).fill('udp:sensors');
  await form.getByRole('textbox', { name: /^Address/ }).fill('192.168.1.10:5005');
  await form.getByRole('combobox', { name: /^Allowed senders/ }).fill('192.168.1.0/24');
  await form.getByRole('combobox', { name: /^Allowed senders/ }).press('Enter');
  await form.getByRole('button', { name: 'Save device' }).click();
  await expect(form).toBeHidden();

  // A Modbus TCP meter with its register map.
  await page.getByRole('button', { name: 'Add device' }).click();
  form = page.getByRole('dialog', { name: 'Add device' });
  await pick(page, form, /^Kind/, /Modbus/);
  await form.getByRole('textbox', { name: /^Device ID/ }).fill('modbus:meter');
  await form.getByRole('textbox', { name: /^Address/ }).fill('10.0.0.20:502');
  await form.getByRole('textbox', { name: 'Read 1 name' }).fill('power');
  await form.getByRole('button', { name: 'Save device' }).click();
  await expect(form).toBeHidden();

  // A Modbus RTU device and a scanner, by the ids the agent would report.
  await page.getByRole('button', { name: 'Add device' }).click();
  form = page.getByRole('dialog', { name: 'Add device' });
  await pick(page, form, /^Kind/, /Modbus/);
  await form.getByRole('textbox', { name: /^Device ID/ }).fill('usb:0403:6001:RTU1');
  await pick(page, form, /^Transport/, /RTU/);
  await form.getByRole('textbox', { name: /^Baud rate/ }).fill('19200');
  await form.getByRole('button', { name: 'Save device' }).click();
  await expect(form).toBeHidden();

  await page.getByRole('button', { name: 'Add device' }).click();
  form = page.getByRole('dialog', { name: 'Add device' });
  await pick(page, form, /^Kind/, /USB HID/);
  await form.getByRole('textbox', { name: /^Device ID/ }).fill('hid:05e0:1200:S1');
  await form.getByRole('button', { name: 'Save device' }).click();
  await expect(form).toBeHidden();

  // And an ESP32 on USB, read line by line at 115200 baud.
  await page.getByRole('button', { name: 'Add device' }).click();
  form = page.getByRole('dialog', { name: 'Add device' });
  await pick(page, form, /^Kind/, /^Serial/);
  await form.getByRole('textbox', { name: /^Device ID/ }).fill('usb:10c4:ea60:ESP1');
  await form.getByRole('textbox', { name: /^Name/ }).fill('esp32');
  await form.getByRole('textbox', { name: /^Baud rate/ }).fill('115200');
  await form.getByRole('button', { name: 'Save device' }).click();
  await expect(form).toBeHidden();

  // What the server kept is what the page shows after a reload.
  await page.reload();
  const claimed = page.getByRole('list', { name: 'Claimed devices' });
  await expect(claimed.getByText('TCP · connects to 10.0.0.9:4001')).toBeVisible();
  await expect(claimed.getByText('UDP · listens on 192.168.1.10:5005')).toBeVisible();
  await expect(claimed.getByText('Modbus TCP · 10.0.0.20:502 · 1 read')).toBeVisible();
  await expect(claimed.getByText('Modbus RTU · unit 1 · 1 read')).toBeVisible();
  await expect(claimed.getByText('USB HID · keyboard')).toBeVisible();
  await expect(claimed.getByText('Serial · 115200 baud')).toBeVisible();
  const stored = await api<{ agent: { devices: any[] } }>(page, 'GET', `/api/agents/${body.agent.id}`);
  expect(stored.agent.devices.find((d) => d.device_id === 'udp:sensors').udp).toEqual({ address: '192.168.1.10:5005', allow_from: ['192.168.1.0/24'] });
  expect(stored.agent.devices.find((d) => d.device_id === 'tcp:scale').commands).toEqual([{ name: 'tare', payload: 'T\\r\\n' }]);

  // Running a command needs the agent connected; the refusal is shown.
  await page.getByRole('button', { name: 'More for scale' }).click();
  await page.getByRole('menuitem', { name: 'Run a command' }).click();
  const run = page.getByRole('dialog', { name: /Run a command/ });
  await run.getByRole('button', { name: 'Run' }).click();
  await expect(run.getByText('The command did not run')).toBeVisible();
  await run.getByRole('button', { name: 'Close' }).click();

  watch.expectClean('agent page');
});

test('the Agent device sink and the Agent source are picked from a real agent and saved', async ({ page }) => {
  test.setTimeout(120000);
  const agentName = `e2e-agent-${stamp()}`;
  const agentId = await agentWithScale(page, agentName);

  await basics(page, 'sink', `e2e-agent-sink-${stamp()}`, 'Agent device (send a command)');
  await expect(page.getByRole('button', { name: 'Next Step' })).toBeDisabled();
  await pick(page, page, /^Agent/, agentName);
  await pick(page, page, /^Device/, /scale/);
  await pick(page, page, /^Command/, 'set');
  await expect(page.getByText(/Fills \{\{target\}\} from each message/)).toBeVisible();
  const sink = await walkToSave(page, 'sink');
  createdConnectors.push({ kind: 'sink', id: sink.id });
  expect(sink.config).toMatchObject({ agent_id: agentId, device_id: 'tcp:scale', command: 'set' });

  await basics(page, 'source', `e2e-agent-source-${stamp()}`, 'Agent (devices on USB, serial or the LAN)');
  await expect(page.getByRole('button', { name: 'Next Step' })).toBeDisabled();
  await pick(page, page, /^Agent/, agentName);
  await page.getByRole('combobox', { name: /^Devices/ }).click();
  await page.getByRole('option', { name: /scale/ }).click();
  await page.keyboard.press('Escape');
  const source = await walkToSave(page, 'source');
  createdConnectors.push({ kind: 'source', id: source.id });
  expect(source.config).toMatchObject({ agent_id: agentId, devices: 'tcp:scale' });
});
