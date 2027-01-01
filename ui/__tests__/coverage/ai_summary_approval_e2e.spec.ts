/**
 * Scenario: a record is summarized and translated by a model, and the person
 * approving it reads the summary first.
 *
 * The flow runs on the real server against a stand-in model, then the two
 * steps' settings and the approval are opened in the browser.
 */
import { createServer } from 'http';
import type { AddressInfo } from 'net';
import { test, expect, type Page } from '../fixtures';
import { api, login, stamp } from './helpers';

const BRIEF = '- Drops the orders_old table\n- Cannot be undone without a backup';

/** An OpenAI-compatible model that answers by what the step asked for. */
async function startModel() {
  const server = createServer((req, res) => {
    let body = '';
    req.on('data', (c) => (body += c));
    req.on('end', () => {
      const content = /summari[sz]e/i.test(body) ? BRIEF : '{"t1":"Remove the old table"}';
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({ model: 'm', choices: [{ message: { content }, finish_reason: 'stop' }], usage: { prompt_tokens: 9, completion_tokens: 3 } }));
    });
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  return { url: `http://127.0.0.1:${(server.address() as AddressInfo).port}/v1`, stop: () => server.close() };
}

/** Saves a picture in light and dark when AI_SHOTS names a folder. */
async function shoot(page: Page, name: string) {
  if (!process.env.AI_SHOTS) return;
  for (const scheme of ['light', 'dark']) {
    await page.evaluate((s) => document.documentElement.setAttribute('data-mantine-color-scheme', s), scheme);
    await page.waitForTimeout(600);
    await page.screenshot({ path: `${process.env.AI_SHOTS}/${name}-${scheme}.png` });
  }
  await page.evaluate(() => document.documentElement.setAttribute('data-mantine-color-scheme', 'light'));
}

test('a summary written by a Summarize step is what the approver reads first', async ({ page }) => {
  test.setTimeout(120_000);
  const model = await startModel();
  const id = stamp();
  let source = '';
  let workflow = '';
  try {
    await login(page);
    source = (await api(page, 'POST', '/api/sources', {
      name: `ai-src-${id}`, type: 'webhook', vhost: 'default', active: false, config: { path: `/ai-${id}` },
      sample: JSON.stringify({ title: 'Hapus tabel lama', sql: 'DROP TABLE orders_old' }),
    })).id;
    const ai = { provider: 'openai_compatible', model: 'm', baseUrl: model.url };
    workflow = (await api(page, 'POST', '/api/workflows', {
      name: `Change requests ${id}`, vhost: 'default', active: false,
      nodes: [
        { id: 'n-src', type: 'source', ref_id: source, x: 80, y: 120 },
        { id: 'n-tr', type: 'transformation', x: 340, y: 120, config: { ...ai, transType: 'ai_translate', label: 'Translate', fields: 'title', targetLanguage: 'English' } },
        { id: 'n-sum', type: 'transformation', x: 600, y: 120, config: { ...ai, transType: 'ai_summarize', label: 'Summarize', style: 'bullets', length: '5', targetField: 'summary' } },
        { id: 'n-ok', type: 'approval', x: 860, y: 120, config: { label: 'Approve', brief: '{{.title_translated}}\n{{.summary}}' } },
      ],
      edges: [
        { id: 'e1', source_id: 'n-src', target_id: 'n-tr' },
        { id: 'e2', source_id: 'n-tr', target_id: 'n-sum' },
        { id: 'e3', source_id: 'n-sum', target_id: 'n-ok' },
      ],
    })).id;
    const run = await api(page, 'POST', `/api/workflows/${workflow}/run`, { message: { title: 'Hapus tabel lama', sql: 'DROP TABLE orders_old' } });
    expect(run.status, JSON.stringify(run)).toBe('waiting');

    await page.goto(`/workflows/${workflow}/edit`);
    const step = (label: string) => page.locator('.react-flow__node').filter({ hasText: label }).first();
    await expect(page.locator('.react-flow__node')).toHaveCount(4, { timeout: 30_000 });
    await step('Translate').dblclick();
    await expect(page.getByLabel(/^Fields to translate/)).toHaveValue('title');
    await expect(page.getByLabel(/^Translate into/)).toHaveValue('English');
    await page.getByLabel(/^Ending of the new fields/).scrollIntoViewIfNeeded();
    await shoot(page, 'translate');
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await step('Summarize').dblclick();
    await expect(page.getByLabel('Most bullet points')).toHaveValue('5');
    await page.getByLabel(/^Target field/).scrollIntoViewIfNeeded();
    await shoot(page, 'summarize');
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await step('Approve').dblclick();
    await expect(page.getByLabel(/^Summary to show/)).toHaveValue('{{.title_translated}}\n{{.summary}}');
    await shoot(page, 'approval-step');

    await page.goto('/approvals?tab=held');
    const row = page.getByRole('row').filter({ hasText: `Change requests ${id}` });
    await expect(row.getByRole('button', { name: 'Approve' })).toHaveCount(0);
    await row.getByRole('button', { name: 'Review' }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog.getByText(/^Remove the old table\s+- Drops the orders_old table\s+- Cannot be undone/)).toBeVisible();
    await shoot(page, 'approval-review');
    await dialog.getByRole('button', { name: 'Approve' }).click();
    await expect(dialog).toHaveCount(0);
  } finally {
    model.stop();
    if (workflow) await api(page, 'DELETE', `/api/workflows/${workflow}`).catch(() => {});
    if (source) await api(page, 'DELETE', `/api/sources/${source}`).catch(() => {});
  }
});
