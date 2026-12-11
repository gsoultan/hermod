import { readFileSync } from 'node:fs';
import path from 'node:path';
import vm from 'node:vm';
import { describe, expect, it, vi } from 'vitest';

// public/sw-takeover.js runs inside the service worker (importScripts), so it
// is loaded here into a sandbox with a fake worker scope.
const source = readFileSync(path.resolve(__dirname, '../../public/sw-takeover.js'), 'utf8');

type Handler = (event: { waitUntil(p: Promise<unknown>): void }) => void;

/** cachesHeld: each cache name and the URLs stored in it. */
function worker(cachesHeld: Record<string, string[]>, tabs: string[]) {
  const handlers: Record<string, Handler[]> = {};
  const navigate = vi.fn(async (_tab: string, _to: string) => undefined);
  const self = {
    addEventListener: (type: string, h: Handler) => { (handlers[type] ??= []).push(h); },
    clients: {
      claim: vi.fn(async () => undefined),
      matchAll: vi.fn(async (_opts: unknown) => tabs.map((url) => ({ url, navigate: (to: string) => navigate(url, to) }))),
    },
  };
  const caches = {
    keys: async () => Object.keys(cachesHeld),
    open: async (name: string) => ({ keys: async () => (cachesHeld[name] ?? []).map((url) => ({ url })) }),
  };
  vm.runInNewContext(source, { self, caches });
  const fire = async (type: string) => {
    const waits: Promise<unknown>[] = [];
    for (const h of handlers[type] ?? []) h({ waitUntil: (p) => waits.push(p) });
    await Promise.all(waits);
  };
  const update = async () => { await fire('install'); await fire('activate'); };
  return { update, navigate, claim: self.clients.claim, matchAll: self.clients.matchAll };
}

const OLD_PRECACHE = {
  'workbox-precache-v2-https://hermod.example/': [
    'https://hermod.example/index.html?__WB_REVISION__=36f0',
    'https://hermod.example/assets/index-DsRSI9_B.js',
  ],
  'hermod-shell': ['https://hermod.example/index.html'],
};

describe('sw-takeover', () => {
  // Regression: a browser that had loaded Hermod v1.30.2 or older kept showing
  // that build (the Flows table with its Route column, under a sidebar that
  // read "v1.30.4", because the version comes from the server) after the
  // server was upgraded. The old worker answered page loads from its precache,
  // and the old page has no code that reloads into a new build. The new worker
  // must reload those tabs itself when it takes over from such a worker.
  it('reloads every open tab when it replaces a worker that precached the page', async () => {
    const w = worker(OLD_PRECACHE, ['https://hermod.example/workflows', 'https://hermod.example/']);
    await w.update();
    expect(w.claim).toHaveBeenCalled();
    expect(w.matchAll).toHaveBeenCalledWith({ type: 'window', includeUncontrolled: true });
    expect(w.navigate).toHaveBeenCalledTimes(2);
    expect(w.navigate).toHaveBeenCalledWith('https://hermod.example/workflows', 'https://hermod.example/workflows');
  });

  // Regression: activation awaited the reloads, but a page load waits for the
  // worker to finish activating, so the tab hung until the browser gave up.
  it('finishes activating without waiting for the reloads to complete', async () => {
    const w = worker(OLD_PRECACHE, ['https://hermod.example/']);
    w.navigate.mockImplementation(() => new Promise<undefined>(() => {}));
    await expect(Promise.race([w.update().then(() => 'done'), new Promise((r) => setTimeout(() => r('hung'), 200))])).resolves.toBe('done');
    expect(w.navigate).toHaveBeenCalledTimes(1);
  });

  it('still reloads the other tabs when one of them cannot be navigated', async () => {
    const w = worker(OLD_PRECACHE, ['https://hermod.example/a', 'https://hermod.example/b']);
    w.navigate.mockRejectedValueOnce(new TypeError('not controlled'));
    await expect(w.update()).resolves.toBeUndefined();
    expect(w.navigate).toHaveBeenCalledTimes(2);
  });

  it('does not reload anything on a first visit, when there was no old worker', async () => {
    const w = worker({}, ['https://hermod.example/']);
    await w.update();
    expect(w.navigate).not.toHaveBeenCalled();
  });

  it('does not reload on an update between workers whose precache holds only the web manifest', async () => {
    const w = worker({
      'workbox-precache-v2-https://hermod.example/': ['https://hermod.example/manifest.webmanifest?__WB_REVISION__=af21'],
      'hermod-shell': ['https://hermod.example/index.html'],
      'hermod-assets': ['https://hermod.example/assets/index-DCn_hmdS.js'],
    }, ['https://hermod.example/']);
    await w.update();
    expect(w.navigate).not.toHaveBeenCalled();
  });
});
