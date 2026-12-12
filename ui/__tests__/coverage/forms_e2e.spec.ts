/**
 * Scenario FM: a form built in Hermod, filled in by a person and checked by
 * the server, with the answers arriving at the workflow's sink.
 *
 * FM1  The public page is filled in and sent like a person would; the answers
 *      arrive with their types (a number as a number, a long number as text,
 *      ticked options as a list, multiline text intact), and nothing the form
 *      did not ask for.
 * FM2  The saved fields show again when the source is opened ("after save the
 *      fields can't be shown").
 * FM3  What a script sends straight to the form's URL is checked: no page
 *      token is refused, answers that break the rules are refused, and markup
 *      is stored as text and never runs on the form page.
 */
import { test, expect, type Page } from '@playwright/test';
import { apiBaseURL } from '../../../scripts/dev-ports';
import { api, Cleanup, createSink, createSource, createWorkflow, login, Receiver, stamp, startWorkflow } from './helpers';

const cleanup = new Cleanup();
test.afterEach(async () => cleanup.run());

const FIELDS = [
  { id: 'f1', type: 'text', name: 'name', label: 'Name', required: true, max_length: 80 },
  { id: 'f2', type: 'email', name: 'email', label: 'Email', required: true },
  { id: 'f3', type: 'textarea', name: 'message', label: 'Message', max_length: 500 },
  { id: 'f4', type: 'number', name: 'seats', label: 'Seats', number_kind: 'integer' },
  { id: 'f5', type: 'number', name: 'account', label: 'Account number', number_kind: 'integer' },
  { id: 'f6', type: 'one', name: 'plan', label: 'Plan', options: ['Basic', 'Pro'], render: 'radio' },
  { id: 'f7', type: 'multiple', name: 'topics', label: 'Topics', options: ['Sales', 'Support', 'Billing'] },
  { id: 'f8', type: 'image', name: 'photo', label: 'Photo', max_size_mb: 1 },
];

// The smallest valid PNG: 1x1, transparent.
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=', 'base64');

async function formFlow(page: Page) {
  const r = new Receiver();
  const base = await r.start();
  cleanup.add(() => r.stop());
  const tag = stamp();
  const name = `cov-form-${tag}`;
  // Saved the way the builder saves it: the list itself, which the server keeps as JSON text.
  const src = await createSource(page, cleanup, {
    name: `cov-fm-src-${tag}`,
    type: 'form',
    config: { path: name, fields: FIELDS, form_title: 'Contact us', min_submit_time: '1000' },
  });
  const snk = await createSink(page, cleanup, { name: `cov-fm-snk-${tag}`, type: 'http', config: { url: `${base}/fm`, method: 'POST' } });
  const wf = await createWorkflow(page, cleanup, {
    name: `cov-fm-wf-${tag}`,
    nodes: [
      { id: 's', type: 'source', ref_id: src.id, x: 0, y: 0 },
      { id: 'k', type: 'sink', ref_id: snk.id, x: 400, y: 0 },
    ],
    edges: [{ id: 'e', source_id: 's', target_id: 'k' }],
  });
  await startWorkflow(page, wf.id);
  return { r, name, sourceId: src.id };
}

test('FM1: a person fills in the form and typed answers arrive at the sink', async ({ page, browser }) => {
  await login(page);
  const { r, name } = await formFlow(page);

  const visitor = await browser.newPage();
  await visitor.goto(`${apiBaseURL()}/forms/${name}`);
  await expect(visitor.getByRole('heading', { name: 'Contact us' })).toBeVisible();
  await visitor.getByLabel('Name *').fill('Ada Lovelace');
  await visitor.getByLabel('Email *').fill('ada@example.com');
  await visitor.getByLabel('Message').fill('Line one\nLine two <b>bold?</b>');
  await visitor.getByLabel('Seats').fill('12');
  await visitor.getByLabel('Account number').fill('9007199254740993');
  await visitor.getByLabel('Pro').check();
  await visitor.getByLabel('Topics').selectOption(['Sales', 'Billing']);
  await visitor.getByLabel('Photo').setInputFiles({ name: 'C:\\Users\\ada\\me.png', mimeType: 'image/png', buffer: PNG });
  await visitor.waitForTimeout(1200); // past the form's 1 s minimum
  await visitor.getByRole('button', { name: 'Submit' }).click();
  await expect(visitor.getByRole('heading', { name: 'Thank you!' })).toBeVisible();
  await visitor.close();

  const [got] = await r.waitFor('/fm');
  const body = got.body as Record<string, any>;
  const data = (body.after ?? body.data ?? body) as Record<string, unknown>;
  expect(data).toMatchObject({
    name: 'Ada Lovelace',
    email: 'ada@example.com',
    message: 'Line one\r\nLine two <b>bold?</b>',
    seats: 12,
    account: '9007199254740993',
    plan: 'Pro',
    topics: ['Sales', 'Billing'],
  });
  for (const k of ['hf_token', 'website']) expect(data).not.toHaveProperty(k);
  const [photo] = data.photo as Array<Record<string, unknown>>;
  expect(photo).toMatchObject({ type: 'image/png', size: PNG.length, data: PNG.toString('base64') });
  expect(String(photo.name)).not.toContain('\\');
});

test('FM2: the saved fields show again when the source is opened', async ({ page }) => {
  await login(page);
  const { sourceId } = await formFlow(page);
  await page.goto(`/sources/${sourceId}/edit`);
  await page.getByRole('button', { name: 'Next Step' }).click();
  await expect(page.getByText('8 fields')).toBeVisible({ timeout: 15000 });
  await page.getByRole('button', { name: /Configure Form Fields/ }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByText('Account number').first()).toBeVisible();
  await expect(dialog.getByText('Message').first()).toBeVisible();
});

test('FM3: what a script posts straight to the form is checked', async ({ page }) => {
  await login(page);
  const { r, name } = await formFlow(page);
  const url = `${apiBaseURL()}/api/forms/${name}`;

  const noPage = await page.request.post(url, { form: { name: 'bot', email: 'bot@example.com' } });
  expect(noPage.status(), 'a browser-style post that never loaded the page').toBe(403);

  const badEmail = await page.request.post(url, { data: { name: 'x', email: 'not-an-email' } });
  expect(badEmail.status()).toBe(400);
  const badChoice = await page.request.post(url, { data: { name: 'x', email: 'a@b.co', plan: 'Free' } });
  expect(badChoice.status()).toBe(400);

  const xss = '<script>alert(1)</script>';
  const ok = await page.request.post(url, { data: { name: xss, email: 'a@b.co', is_admin: true } });
  expect(ok.status(), await ok.text()).toBe(202);
  const [got] = await r.waitFor('/fm');
  const body = got.body as Record<string, any>;
  const data = (body.after ?? body.data ?? body) as Record<string, unknown>;
  expect(data.name).toBe(xss); // stored as the text it is
  expect(data).not.toHaveProperty('is_admin');

  const pageRes = await page.request.get(`${apiBaseURL()}/forms/${name}`);
  expect(pageRes.headers()['content-security-policy']).toContain("default-src 'none'");
  expect(await api(page, 'GET', '/api/sources?limit=1')).toBeTruthy();
});
