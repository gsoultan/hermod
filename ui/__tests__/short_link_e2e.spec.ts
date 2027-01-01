import { test, expect } from './fixtures';
import http from 'node:http';
import type { AddressInfo } from 'node:net';
import { login, apiRequest } from './support/auth';

/**
 * The Short Link step through the real editor: a saved node is opened, its
 * Live Preview checks the short server with the key and shows the address,
 * and no link is made on the server.
 */
const created: { workflows: string[]; sources: string[] } = { workflows: [], sources: [] };

test.afterEach(async ({ page }) => {
  for (const id of created.workflows.splice(0)) {
    await apiRequest(page, `/api/workflows/${id}`, { method: 'DELETE' }).catch(() => {});
  }
  for (const id of created.sources.splice(0)) {
    await apiRequest(page, `/api/sources/${id}`, { method: 'DELETE' }).catch(() => {});
  }
});

test('short_link previews the short address and makes no link', async ({ page }) => {
  test.setTimeout(120000);
  const calls: string[] = [];
  const server = http.createServer((req, res) => {
    calls.push(`${req.method} ${req.url} ${req.headers.authorization}`);
    res.writeHead(200, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify({ links: [], next: '' }));
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const shortURL = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  try {
    await login(page);
    const stamp = Date.now();
    const post = async (path: string, body: unknown) => {
      const res = await apiRequest(page, path, { method: 'POST', body });
      if (res.status >= 400) throw new Error(`fixture setup failed: POST ${path} -> ${res.status} ${res.body}`);
      return JSON.parse(res.body);
    };
    const source = await post('/api/sources', {
      name: `short-src-${stamp}`, type: 'webhook', vhost: 'default', active: false,
      config: { path: `/short-${stamp}` },
      sample: JSON.stringify({ operation: 'snapshot', table: 'invoices', after: { no: 42, pay_url: 'https://example.com/pay/42' } }),
    });
    created.sources.push(source.id);
    const workflow = await post('/api/workflows', {
      name: `short-${stamp}`, vhost: 'default', active: false,
      nodes: [
        { id: 'n-src', type: 'source', ref_id: source.id, x: 100, y: 100 },
        {
          id: 'n-short', type: 'transformation', x: 400, y: 100,
          config: {
            transType: 'short_link', label: 'Short Link', url: '{{.after.pay_url}}', baseUrl: shortURL,
            apiKey: 'sk_e2e', alias: 'inv-{{.after.no}}', expiresInDays: 30, targetField: 'short_url',
          },
        },
      ],
      edges: [{ id: 'e', source_id: 'n-src', target_id: 'n-short' }],
    });
    created.workflows.push(workflow.id);

    await page.goto(`/workflows/${workflow.id}/edit`);
    const nodes = page.locator('.react-flow__node');
    await expect(nodes).toHaveCount(2, { timeout: 30000 });
    await nodes.nth(1).dblclick();
    await expect(page.getByLabel(/long address/i)).toHaveValue('{{.after.pay_url}}');
    // Typed in above, moved into the vhost's secrets on save.
    await expect(page.getByLabel(/api key/i)).toHaveValue(/^\{\{secret\.WF_.*_SHORT_LINK_APIKEY\}\}$/);
    await page.getByRole('button', { name: 'Test on the sample record' }).click();
    await expect(page.getByText('Last test succeeded')).toBeVisible({ timeout: 20000 });
    await expect(page.getByText(`"${shortURL}/inv-42"`).first()).toBeVisible();

    if (process.env.SHORT_LINK_SHOTS) {
      for (const scheme of ['light', 'dark']) {
        await page.evaluate((s) => document.documentElement.setAttribute('data-mantine-color-scheme', s), scheme);
        await page.waitForTimeout(6000);
        await page.screenshot({ path: `${process.env.SHORT_LINK_SHOTS}/step-${scheme}.png` });
      }
    }

    expect(calls.length).toBeGreaterThan(0);
    expect(new Set(calls)).toEqual(new Set(['GET /api/v1/links?limit=1 Bearer sk_e2e']));
  } finally {
    server.close();
  }
});
