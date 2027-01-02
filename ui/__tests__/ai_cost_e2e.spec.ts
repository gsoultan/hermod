import { test, expect } from './fixtures';
import http from 'node:http';
import type { AddressInfo } from 'node:net';
import { login, apiRequest } from './support/auth';

/**
 * An AI step through the real editor: what a preview costs is shown before
 * anything is called, the call is made only on Run Preview, and with the answer
 * cache on the same question is not asked twice. Then the run history shows
 * what a run cost.
 */
const created: { workflows: string[]; sources: string[] } = { workflows: [], sources: [] };
const noBudget = { disabled: false };

test.afterEach(async ({ page }) => {
  for (const id of created.workflows.splice(0)) {
    await apiRequest(page, `/api/workflows/${id}`, { method: 'DELETE' }).catch(() => {});
  }
  for (const id of created.sources.splice(0)) {
    await apiRequest(page, `/api/sources/${id}`, { method: 'DELETE' }).catch(() => {});
  }
  await apiRequest(page, '/api/vhosts/default/ai/budget', { method: 'PUT', body: noBudget }).catch(() => {});
});

test('an AI step shows its cost, calls on demand and reuses its answer', async ({ page }) => {
  test.setTimeout(150000);
  let calls = 0;
  const server = http.createServer((req, res) => {
    req.resume();
    calls++;
    res.writeHead(200, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify({
      model: 'support-model',
      choices: [{ message: { content: 'Refund approved, within 5 days.' }, finish_reason: 'stop' }],
      usage: { prompt_tokens: 42, completion_tokens: 9 },
    }));
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const baseUrl = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  const shot = async (name: string) => {
    if (!process.env.AI_COST_SHOTS) return;
    for (const scheme of ['light', 'dark']) {
      await page.evaluate((s) => document.documentElement.setAttribute('data-mantine-color-scheme', s), scheme);
      await page.waitForTimeout(600);
      await page.screenshot({ path: `${process.env.AI_COST_SHOTS}/${name}-${scheme}.png` });
    }
    await page.evaluate(() => document.documentElement.setAttribute('data-mantine-color-scheme', 'light'));
  };
  try {
    await login(page);
    const stamp = Date.now();
    const send = async (method: string, path: string, body: unknown) => {
      const res = await apiRequest(page, path, { method, body });
      if (res.status >= 400) throw new Error(`fixture setup failed: ${method} ${path} -> ${res.status} ${res.body}`);
      return JSON.parse(res.body);
    };
    await send('PUT', '/api/vhosts/default/ai/budget', {
      disabled: false, currency: 'USD', prices: [{ model: 'support-model', input_per_million: 3, output_per_million: 15 }],
    });
    const record = { subject: `Refund for order ${stamp}`, body: 'The parcel never arrived.' };
    const source = await send('POST', '/api/sources', {
      name: `ai-src-${stamp}`, type: 'webhook', vhost: 'default', active: false,
      config: { path: `/ai-${stamp}` }, sample: JSON.stringify(record),
    });
    created.sources.push(source.id);
    const workflow = await send('POST', '/api/workflows', {
      name: `Answer support mail ${stamp}`, vhost: 'default', active: false,
      nodes: [
        { id: 'n-src', type: 'source', ref_id: source.id, x: 100, y: 100 },
        {
          id: 'n-ai', type: 'transformation', x: 400, y: 100,
          config: {
            transType: 'ai_prompt', label: 'Draft a reply', provider: 'ollama', model: 'support-model', baseUrl,
            prompt: 'Answer this customer: {{.subject}}. {{.body}}', targetField: 'reply', maxTokens: '500', cacheAnswers: true,
          },
        },
      ],
      edges: [{ id: 'e', source_id: 'n-src', target_id: 'n-ai' }],
    });
    created.workflows.push(workflow.id);

    await page.goto(`/workflows/${workflow.id}/edit`);
    const nodes = page.locator('.react-flow__node');
    await expect(nodes).toHaveCount(2, { timeout: 30000 });
    await nodes.nth(1).dblclick();
    const cost = page.getByTestId('preview-cost');
    await expect(cost).toContainText(/One run costs between [\d.]+ and 0\.0076 USD/, { timeout: 20000 });
    await page.waitForTimeout(1500);
    expect(calls).toBe(0);
    await page.getByText('Answer cache', { exact: true }).click();
    await shot('estimate');

    await page.getByRole('button', { name: 'Run Preview' }).click();
    await expect(cost).toContainText('Last run: 42 in · 9 out · 0.00026 USD', { timeout: 20000 });
    await expect(cost).toContainText('The next run is free');
    await page.getByRole('button', { name: 'Run Preview' }).click();
    await expect(cost).toContainText('Last run: free, from the answer cache');
    await shot('after-run');
    expect(calls).toBe(1);

    const run = await send('POST', `/api/workflows/${workflow.id}/run`, { message: { ...record, subject: 'Another' }, source_node_id: 'n-src' });
    await send('POST', `/api/workflows/${workflow.id}/run`, { message: { ...record, subject: 'Another' }, source_node_id: 'n-src' });
    expect(calls).toBe(2);
    // A run's trace is written just after the run answers.
    await expect.poll(async () => JSON.parse((await apiRequest(page, `/api/workflows/${workflow.id}/executions/${run.run_id}`)).body).ai, { timeout: 15000 }).toMatchObject({ calls: 1, priced_calls: 1, cost_micros: 261, currency: 'USD' });
    await page.goto(`/workflows/${workflow.id}?tab=runs`);
    await expect(page.getByText('0.00026 USD').first()).toBeVisible({ timeout: 20000 });
    await page.getByText('0.00026 USD').first().click();
    await page.waitForTimeout(800);
    await shot('runs');
  } finally {
    server.close();
  }
});
