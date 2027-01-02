import { createServer, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { test, expect, type Page } from './fixtures';
import { login, apiRequest } from './support/auth';

/**
 * A saved AI connection, from saving it to an AI step answering through it.
 *
 * The model is a small OpenAI-compatible server this spec runs, so the whole
 * path is real: the connection and the data residency rule are saved on the
 * page, the step names the connection, and the live preview shows the model's
 * answer, or the refusal once the rule does not allow where the model is.
 */

let model: Server;
let address = '';
let authorised = 0;
let calls = 0;

test.beforeAll(async () => {
  model = createServer((req, res) => {
    req.resume();
    req.on('end', () => {
      calls++;
      if (req.headers.authorization === 'Bearer e2e-key') authorised++;
      res.setHeader('Content-Type', 'application/json');
      res.end(JSON.stringify({
        id: 'x', object: 'chat.completion', model: 'house-model',
        choices: [{ index: 0, finish_reason: 'stop', message: { role: 'assistant', content: 'answered by the house model' } }],
        usage: { prompt_tokens: 3, completion_tokens: 5, total_tokens: 8 },
      }));
    });
  });
  await new Promise<void>((done) => model.listen(0, '127.0.0.1', done));
  address = `http://127.0.0.1:${(model.address() as AddressInfo).port}/v1`;
});

test.afterAll(() => { model.close(); });

const created: { workflows: string[]; sources: string[]; connections: string[]; secrets: string[] } = {
  workflows: [], sources: [], connections: [], secrets: [],
};

const remove = (page: Page, path: string) => apiRequest(page, path, { method: 'DELETE' }).catch(() => {});

test.afterEach(async ({ page }) => {
  await apiRequest(page, '/api/vhosts/default/ai/residency', { method: 'PUT', body: { restricted: false } }).catch(() => {});
  // Workflows first: a connection in use is not deleted.
  for (const id of created.workflows.splice(0)) await remove(page, `/api/workflows/${id}`);
  for (const id of created.sources.splice(0)) await remove(page, `/api/sources/${id}`);
  for (const name of created.connections.splice(0)) await remove(page, `/api/vhosts/default/ai/connections/${name}`);
  for (const name of created.secrets.splice(0)) await remove(page, `/api/vhosts/default/secrets/${name}`);
});

test('an AI step answers through a saved connection, until the rule forbids it', async ({ page }) => {
  test.setTimeout(120000);
  await login(page);
  const stamp = Date.now();
  const name = `house-${stamp}`;
  const secret = `E2E_AI_${stamp}`;
  const api = async (method: string, path: string, body: unknown) => {
    const res = await apiRequest(page, path, { method, body });
    if (res.status >= 400) throw new Error(`${method} ${path} -> ${res.status} ${res.body}`);
    return res.body ? JSON.parse(res.body) : undefined;
  };
  await api('PUT', `/api/vhosts/default/secrets/${secret}`, { value: 'e2e-key' });
  created.secrets.push(secret);

  // Save the connection, testing it first.
  await page.evaluate(() => localStorage.setItem('hermod_selected_vhost', 'default'));
  await page.goto('/connections?tab=ai');
  await page.getByRole('button', { name: 'Add connection' }).first().click();
  const dialog = page.getByRole('dialog', { name: 'Add AI connection' });
  await dialog.getByRole('textbox', { name: 'Name' }).fill(name);
  await dialog.getByRole('combobox', { name: 'Provider' }).click();
  await page.getByRole('option', { name: 'Other OpenAI-compatible' }).click();
  await dialog.getByRole('combobox', { name: 'Model' }).fill('house-model');
  await dialog.getByRole('combobox', { name: 'API key secret' }).fill(secret);
  await dialog.getByRole('textbox', { name: 'Base URL' }).fill(address);
  await dialog.getByRole('button', { name: 'Test connection' }).click();
  await expect(dialog.getByText('The connection works')).toBeVisible();
  created.connections.push(name);
  await dialog.getByRole('button', { name: 'Save connection' }).click();
  await expect(dialog).toBeHidden();
  const row = page.getByRole('row').filter({ hasText: name });
  await expect(row).toContainText('Self-hosted');

  // A step that holds nothing but the connection's name.
  const source = await api('POST', '/api/sources', {
    name: `ai-conn-src-${stamp}`, type: 'webhook', vhost: 'default', active: false,
    config: { path: `/ai-conn-${stamp}` }, sample: JSON.stringify({ id: 1 }),
  });
  created.sources.push(source.id);
  const workflow = await api('POST', '/api/workflows', {
    name: `ai-conn-${stamp}`, vhost: 'default', active: false,
    nodes: [
      { id: 'n-src', type: 'source', ref_id: source.id, x: 100, y: 100 },
      {
        id: 'n-ai', type: 'transformation', x: 400, y: 100,
        config: { transType: 'ai_prompt', connection: name, prompt: 'Say something', targetField: 'answer' },
      },
    ],
    edges: [{ id: 'e', source_id: 'n-src', target_id: 'n-ai' }],
  });
  created.workflows.push(workflow.id);

  const openStep = async () => {
    await page.goto(`/workflows/${workflow.id}/edit`);
    await page.waitForLoadState('networkidle');
    await expect(page.locator('.react-flow__node')).toHaveCount(2, { timeout: 30000 });
    await page.locator('.react-flow__node').nth(1).dblclick();
    await expect(page.getByRole('combobox', { name: 'Saved connection' })).toHaveValue(new RegExp(`^${name}`));
  };
  // Each run is a paid call, so it is made only when asked for.
  const runPreview = async () => {
    const answered = page.waitForResponse((r) => r.url().includes('/api/transformations/test'));
    await page.getByRole('button', { name: 'Run Preview' }).click();
    await answered;
  };
  await openStep();
  await runPreview();
  await expect(page.getByTestId('live-preview')).toContainText('answered by the house model', { timeout: 30000 });
  expect(authorised).toBeGreaterThan(1);

  // The page names the flow that uses it, and the server refuses to delete it.
  await page.goto('/connections?tab=ai');
  await expect(row).toContainText(`ai-conn-${stamp}`);
  expect((await apiRequest(page, `/api/vhosts/default/ai/connections/${name}`, { method: 'DELETE' })).status).toBe(409);

  // A cloud-run model at the same private address leaves it, so a self-hosted
  // rule refuses the step without a call.
  await page.getByRole('radio', { name: 'Only self-hosted' }).check();
  await page.getByRole('button', { name: 'Save rule' }).click();
  await page.getByRole('button', { name: 'Apply limit' }).click();
  await expect(page.getByRole('button', { name: 'Save rule' })).toBeDisabled();
  await api('PUT', `/api/vhosts/default/ai/connections/${name}`, {
    provider: 'ollama', model: 'house:cloud', base_url: address,
  });
  await page.reload();
  await expect(row).toContainText('Unknown, not allowed');
  const before = calls;
  await openStep();
  await expect(page.getByText('Not allowed in this virtual host')).toBeVisible();
  await runPreview();
  expect(calls).toBe(before);
});
