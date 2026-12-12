import { describe, it, expect, vi, beforeEach } from 'vitest'
import {
  decideUpdate,
  servedBuild,
  setUnsavedWork,
  hasUnsavedWork,
  registerUnsavedCheck,
  recoverFromStaleChunk,
  isChunkLoadError,
  forceIntoBuild,
  forcedFor,
} from '@/lib/appUpdate'

// After Hermod updates itself, a tab that was already open kept running the
// old build until someone hard-refreshed: new pages never appeared, and any
// screen whose code had changed broke when it asked for a file the update had
// deleted. These pin how the running app notices a new build and moves to it.
describe('decideUpdate', () => {
  it('stays put while the server serves the build that is running', () => {
    expect(decideUpdate({ running: 'b1', served: 'b1', unsaved: false, triedFor: null })).toBe('current')
  })

  it('reloads into a new build straight away', () => {
    expect(decideUpdate({ running: 'b1', served: 'b2', unsaved: false, triedFor: null })).toBe('reload')
  })

  it('does not throw away unsaved work: it asks instead', () => {
    expect(decideUpdate({ running: 'b1', served: 'b2', unsaved: true, triedFor: null })).toBe('ask')
  })

  // A plain reload did not move the tab: the old service worker answered it
  // with its own copy of the old page. Asking the person to click Reload only
  // got the same old page again, so the notice came back after every click.
  it('clears the old service worker when a plain reload for that build did not take', () => {
    expect(decideUpdate({ running: 'b1', served: 'b2', unsaved: false, triedFor: 'b2', forcedFor: null })).toBe('force')
  })

  it('asks rather than loop when even clearing the worker did not move the tab', () => {
    expect(decideUpdate({ running: 'b1', served: 'b2', unsaved: false, triedFor: 'b2', forcedFor: 'b2' })).toBe('ask')
  })

  it('never clears anything over unsaved work', () => {
    expect(decideUpdate({ running: 'b1', served: 'b2', unsaved: true, triedFor: 'b2', forcedFor: null })).toBe('ask')
  })

  it('does nothing when the served build is unknown, or in development', () => {
    expect(decideUpdate({ running: 'b1', served: null, unsaved: false, triedFor: null })).toBe('current')
    expect(decideUpdate({ running: 'dev', served: 'b2', unsaved: false, triedFor: null })).toBe('current')
  })
})

describe('servedBuild', () => {
  it('reads the build id without any cache', async () => {
    const fetchImpl = vi.fn().mockResolvedValue(new Response(JSON.stringify({ build: 'b2' }), { status: 200 }))
    expect(await servedBuild(fetchImpl)).toBe('b2')
    expect(fetchImpl.mock.calls[0][0]).toBe('/build.json')
    expect(fetchImpl.mock.calls[0][1]).toMatchObject({ cache: 'no-store' })
  })

  it('is unknown when the server is down or answers with something else', async () => {
    expect(await servedBuild(vi.fn().mockRejectedValue(new TypeError('offline')))).toBeNull()
    expect(await servedBuild(vi.fn().mockResolvedValue(new Response('nope', { status: 404 })))).toBeNull()
    expect(await servedBuild(vi.fn().mockResolvedValue(new Response('<html>', { status: 200 })))).toBeNull()
  })
})

describe('unsaved work', () => {
  it('is tracked per form, so one form saving does not clear another', () => {
    const a = Symbol('a')
    const b = Symbol('b')
    setUnsavedWork(a, true)
    setUnsavedWork(b, true)
    setUnsavedWork(a, false)
    expect(hasUnsavedWork()).toBe(true)
    setUnsavedWork(b, false)
    expect(hasUnsavedWork()).toBe(false)
  })

  // The flow editor keeps its edits in a store, not in a form.
  it('asks registered checks, until they are removed', () => {
    let dirty = true
    const remove = registerUnsavedCheck(() => dirty)
    expect(hasUnsavedWork()).toBe(true)
    dirty = false
    expect(hasUnsavedWork()).toBe(false)
    dirty = true
    remove()
    expect(hasUnsavedWork()).toBe(false)
  })
})

describe('recoverFromStaleChunk', () => {
  let store: Map<string, string>
  const storage = () => ({
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => void store.set(k, v),
  })
  beforeEach(() => { store = new Map() })

  it('reloads once when a chunk the update removed fails to load', () => {
    const reload = vi.fn()
    const force = vi.fn()
    const event = { preventDefault: vi.fn() }
    expect(recoverFromStaleChunk(event, storage(), reload, force, 1_000_000)).toBe(true)
    expect(event.preventDefault).toHaveBeenCalled()
    expect(reload).toHaveBeenCalledOnce()
    expect(force).not.toHaveBeenCalled()
  })

  // After an upgrade a browser kept failing every page's code even after a
  // reload, a hard reload included, and ended on "Importing a module script
  // failed": what it had stored from the old build kept answering. Only
  // clearing the site's data got it out. The second failure now does that.
  it('clears the service worker and its stores when the chunk still fails after the reload', () => {
    const reload = vi.fn()
    const force = vi.fn()
    recoverFromStaleChunk({ preventDefault: vi.fn() }, storage(), reload, force, 1_000_000)
    const again = { preventDefault: vi.fn() }
    expect(recoverFromStaleChunk(again, storage(), reload, force, 1_005_000)).toBe(true)
    expect(again.preventDefault).toHaveBeenCalled()
    expect(force).toHaveBeenCalledOnce()
    expect(reload).toHaveBeenCalledOnce()
  })

  it('does not loop when the chunk is still missing after the clearing too', () => {
    const reload = vi.fn()
    const force = vi.fn()
    recoverFromStaleChunk({ preventDefault: vi.fn() }, storage(), reload, force, 1_000_000)
    recoverFromStaleChunk({ preventDefault: vi.fn() }, storage(), reload, force, 1_005_000)
    const third = { preventDefault: vi.fn() }
    expect(recoverFromStaleChunk(third, storage(), reload, force, 1_010_000)).toBe(false)
    expect(third.preventDefault).not.toHaveBeenCalled()
    expect(reload).toHaveBeenCalledOnce()
    expect(force).toHaveBeenCalledOnce()
  })

  it('tries again once a minute has passed', () => {
    const reload = vi.fn()
    const force = vi.fn()
    recoverFromStaleChunk({ preventDefault: vi.fn() }, storage(), reload, force, 1_000_000)
    expect(recoverFromStaleChunk({ preventDefault: vi.fn() }, storage(), reload, force, 1_070_000)).toBe(true)
    expect(reload).toHaveBeenCalledTimes(2)
    expect(force).not.toHaveBeenCalled()
  })
})

describe('isChunkLoadError', () => {
  it("knows each browser's words for a page's code that did not load", () => {
    expect(isChunkLoadError(new TypeError('Importing a module script failed.'))).toBe(true)
    expect(isChunkLoadError(new TypeError('Failed to fetch dynamically imported module: https://h/assets/a-1.js'))).toBe(true)
    expect(isChunkLoadError(new TypeError('error loading dynamically imported module: https://h/assets/a-1.js'))).toBe(true)
    expect(isChunkLoadError(new Error('Unable to preload CSS for /assets/a-1.css'))).toBe(true)
  })

  it('leaves every other error alone', () => {
    expect(isChunkLoadError(new Error('Unauthorized'))).toBe(false)
    expect(isChunkLoadError('Importing a module script failed.')).toBe(false)
    expect(isChunkLoadError(undefined)).toBe(false)
  })
})

// The update notice kept coming back after Reload: a service worker from an
// older build answered every page load with the page it had stored, so the
// reload ran the old build again and saw the new one still waiting. Clearing
// the worker and its stores makes the next load come from the server.
describe('forceIntoBuild', () => {
  let store: Map<string, string>
  const storage = () => ({
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => void store.set(k, v),
  })
  beforeEach(() => { store = new Map() })

  it('removes every service worker and every cache, then reloads', async () => {
    const order: string[] = []
    const regs = [
      { unregister: vi.fn(async () => { order.push('unregister'); return true }) },
      { unregister: vi.fn(async () => { order.push('unregister'); return true }) },
    ]
    const cacheStorage = {
      keys: vi.fn(async () => ['workbox-precache-v2', 'hermod-shell']),
      delete: vi.fn(async (name: string) => { order.push(`delete ${name}`); return true }),
    }
    const reload = vi.fn(() => { order.push('reload') })
    await forceIntoBuild('b2', {
      storage: storage(),
      serviceWorker: { getRegistrations: async () => regs },
      cacheStorage,
      reload,
    })
    expect(regs[0].unregister).toHaveBeenCalled()
    expect(regs[1].unregister).toHaveBeenCalled()
    expect(cacheStorage.delete).toHaveBeenCalledWith('workbox-precache-v2')
    expect(cacheStorage.delete).toHaveBeenCalledWith('hermod-shell')
    expect(order.at(-1)).toBe('reload')
    expect(forcedFor(storage())).toBe('b2')
  })

  it('still reloads when the browser has no service worker or cache support, or they fail', async () => {
    const reload = vi.fn()
    await forceIntoBuild('b2', { storage: storage(), serviceWorker: undefined, cacheStorage: undefined, reload })
    expect(reload).toHaveBeenCalledOnce()

    const reload2 = vi.fn()
    await forceIntoBuild('b2', {
      storage: storage(),
      serviceWorker: { getRegistrations: async () => { throw new Error('denied') } },
      cacheStorage: { keys: async () => { throw new Error('denied') }, delete: async () => false },
      reload: reload2,
    })
    expect(reload2).toHaveBeenCalledOnce()
  })
})
