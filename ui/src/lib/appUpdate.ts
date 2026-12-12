/**
 * Moving an open tab onto a new build of the UI.
 *
 * After Hermod updates itself, a tab that was already open kept running the
 * old build until someone hard-refreshed: new screens never appeared, and a
 * page whose code had changed broke when it asked for a file the update had
 * deleted. The server publishes the id of the build it serves at /build.json;
 * the running app knows its own id (__HERMOD_BUILD__, set at build time), and
 * when the two differ it reloads, unless that would throw away unsaved work.
 */

declare const __HERMOD_BUILD__: string | undefined;

/** The build this tab is running. 'dev' under the dev server, which reloads itself. */
export const RUNNING_BUILD: string =
  typeof __HERMOD_BUILD__ === 'string' && __HERMOD_BUILD__ ? __HERMOD_BUILD__ : 'dev';

/** Where the session remembers which build a reload was already tried for. */
const TRIED_KEY = 'hermod-update-tried-for';
/** Where the session remembers which build the service worker was cleared for. */
const FORCED_KEY = 'hermod-update-forced-for';
/** Where the session remembers when a missing chunk last caused a reload. */
const CHUNK_KEY = 'hermod-chunk-reload-at';
/** Where the session remembers when a missing chunk last cleared the service worker. */
const CHUNK_FORCED_KEY = 'hermod-chunk-forced-at';
/** A second missing chunk this soon after a reload means the reload did not help. */
const CHUNK_RETRY_MS = 60_000;

export type UpdateDecision = 'current' | 'reload' | 'force' | 'ask';

/**
 * What to do about the build the server serves. 'reload' first. 'force' when
 * a reload for this build already happened and the old build still runs: a
 * service worker from an older build answers page loads with its own copy of
 * the old page, so another plain reload would only bring that copy back.
 * 'ask' when reloading would lose unsaved work, or when even clearing the
 * worker did not move the tab, so it never loops.
 */
export function decideUpdate(s: {
  running: string;
  served: string | null;
  unsaved: boolean;
  triedFor: string | null;
  forcedFor?: string | null;
}): UpdateDecision {
  if (s.running === 'dev' || !s.served || s.served === s.running) return 'current';
  if (s.unsaved) return 'ask';
  if (s.triedFor !== s.served) return 'reload';
  if (s.forcedFor !== s.served) return 'force';
  return 'ask';
}

/** The build the server serves now, or null when that cannot be told. */
export async function servedBuild(fetchImpl: typeof fetch = fetch): Promise<string | null> {
  try {
    const res = await fetchImpl('/build.json', { cache: 'no-store', credentials: 'same-origin' });
    if (!res.ok) return null;
    const body = (await res.json()) as { build?: unknown };
    return typeof body.build === 'string' && body.build ? body.build : null;
  } catch {
    return null;
  }
}

const unsavedWork = new Set<symbol>();

/** Marks one form as holding, or no longer holding, unsaved changes. */
export function setUnsavedWork(token: symbol, on: boolean) {
  if (on) unsavedWork.add(token);
  else unsavedWork.delete(token);
}

const unsavedChecks = new Set<() => boolean>();

/**
 * Registers a check asked at the moment of an update, for state kept outside
 * React (the flow editor's store). Returns the call that removes it.
 */
export function registerUnsavedCheck(check: () => boolean): () => void {
  unsavedChecks.add(check);
  return () => void unsavedChecks.delete(check);
}

/** Whether any form on the page holds unsaved changes. */
export function hasUnsavedWork(): boolean {
  if (unsavedWork.size > 0) return true;
  for (const check of unsavedChecks) if (check()) return true;
  return false;
}

interface SessionStore {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

/** Which served build a reload was already tried for, this session. */
export function triedFor(storage: SessionStore = sessionStorage): string | null {
  try {
    return storage.getItem(TRIED_KEY);
  } catch {
    return null;
  }
}

/** Which served build the service worker was already cleared for, this session. */
export function forcedFor(storage: SessionStore = sessionStorage): string | null {
  try {
    return storage.getItem(FORCED_KEY);
  } catch {
    return null;
  }
}

interface ForceDeps {
  storage: SessionStore;
  serviceWorker: { getRegistrations(): Promise<ReadonlyArray<{ unregister(): Promise<boolean> }>> } | undefined;
  cacheStorage: { keys(): Promise<string[]>; delete(name: string): Promise<boolean> } | undefined;
  reload: () => void;
}

function browserForceDeps(): ForceDeps {
  return {
    storage: sessionStorage,
    serviceWorker: typeof navigator !== 'undefined' ? navigator.serviceWorker : undefined,
    cacheStorage: typeof caches !== 'undefined' ? caches : undefined,
    reload: () => window.location.reload(),
  };
}

/**
 * Reloads into the new build when a plain reload did not: it removes this
 * site's service workers and the files they stored, so the next page load is
 * answered by the server. The app registers a fresh worker once it loads.
 * Each step is best effort; the reload always happens.
 */
export async function forceIntoBuild(served: string | null, deps: ForceDeps = browserForceDeps()) {
  try {
    if (served) deps.storage.setItem(FORCED_KEY, served);
  } catch {
    // Private mode without storage: the reload still happens.
  }
  const regs = await deps.serviceWorker?.getRegistrations().catch(() => []) ?? [];
  await Promise.all(regs.map((r) => r.unregister().catch(() => false)));
  const names = await deps.cacheStorage?.keys().catch(() => []) ?? [];
  await Promise.all(names.map((n) => deps.cacheStorage!.delete(n).catch(() => false)));
  deps.reload();
}

/**
 * Reloads into the new build. The service worker is asked to fetch the new
 * shell first and given a few seconds to take over, so the reload is served
 * the new index.html rather than the cached old one.
 */
export async function reloadIntoBuild(served: string, storage: SessionStore = sessionStorage) {
  try {
    storage.setItem(TRIED_KEY, served);
  } catch {
    // Private mode without storage: the reload still happens, once per check.
  }
  const sw = typeof navigator !== 'undefined' ? navigator.serviceWorker : undefined;
  const reg = await sw?.getRegistration().catch(() => undefined);
  if (sw && reg) {
    const takenOver = new Promise<void>((resolve) => {
      sw.addEventListener('controllerchange', () => resolve(), { once: true });
      setTimeout(resolve, 5_000);
    });
    await reg.update().catch(() => undefined);
    if (reg.installing || reg.waiting) await takenOver;
  }
  window.location.reload();
}

/**
 * Answers vite:preloadError, raised when a page's code fails to load. After an
 * update that is a chunk the update deleted, and a reload fetches the new
 * build. When the chunk fails again within a minute of that reload, the
 * browser is still answering from what it stored for the old build (a service
 * worker and its caches, which a hard reload does not clear), so the second
 * failure clears those and reloads. A third failure within the minute ends as
 * the error it is instead of a reload loop.
 */
export function recoverFromStaleChunk(
  event: { preventDefault(): void },
  storage: SessionStore,
  reload: () => void,
  force: () => unknown,
  now: number = Date.now(),
): boolean {
  const recent = (key: string) => {
    try {
      const at = Number(storage.getItem(key) ?? 0);
      return at > 0 && now - at < CHUNK_RETRY_MS;
    } catch {
      return false;
    }
  };
  const step = !recent(CHUNK_KEY) ? CHUNK_KEY : !recent(CHUNK_FORCED_KEY) ? CHUNK_FORCED_KEY : null;
  if (!step) return false;
  try {
    storage.setItem(step, String(now));
  } catch {
    return false;
  }
  event.preventDefault();
  if (step === CHUNK_KEY) reload();
  else void force();
  return true;
}

/** Each browser's words for a page's code that did not load, and Vite's for its CSS. */
const CHUNK_ERROR =
  /Importing a module script failed|Failed to fetch dynamically imported module|error loading dynamically imported module|Unable to preload CSS/;

/** Whether an error is a page's code that failed to load, as after an update. */
export function isChunkLoadError(error: unknown): boolean {
  return error instanceof Error && CHUNK_ERROR.test(error.message);
}
