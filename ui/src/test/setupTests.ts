import '@testing-library/jest-dom'
import { format } from 'node:util'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { useSessionStore, type SessionUser } from '@/auth/session'

export const server = setupServer(
  http.get('/api/config/status', () =>
    HttpResponse.json({ configured: true, user_setup: true })
  ),
  // Default to logged out. A test that needs a session calls signInAs(), which
  // seeds the store directly and short-circuits this.
  http.get('/api/me', () => new HttpResponse(null, { status: 401 })),
)

/**
 * Seed an authenticated session.
 *
 * Tests used to fake being logged in with
 * `localStorage.setItem('hermod_token', 'dummy.jwt.token')`, which worked
 * because the app decoded its role out of that token. The session now comes
 * from GET /api/me and lives in a store, so this seeds the store instead —
 * no token, and no network round trip.
 */
export function signInAs(role = 'Administrator', username = 'tester'): void {
  const user: SessionUser = { id: 'u-test', username, role }
  useSessionStore.setState({ user, status: 'authenticated' })
}

/** Seed a resolved, logged-out session. */
export function signOut(): void {
  useSessionStore.setState({ user: null, status: 'anonymous' })
}

// Node exposes an experimental, disabled `localStorage` global that shadows
// jsdom's implementation, leaving `localStorage.setItem` undefined in tests.
// Install a small in-memory polyfill so persisted auth/session logic works.
class MemoryStorage implements Storage {
  private store = new Map<string, string>()
  get length() { return this.store.size }
  clear() { this.store.clear() }
  getItem(key: string) { return this.store.has(key) ? this.store.get(key)! : null }
  key(index: number) { return Array.from(this.store.keys())[index] ?? null }
  removeItem(key: string) { this.store.delete(key) }
  setItem(key: string, value: string) { this.store.set(key, String(value)) }
}

function installStorage(name: 'localStorage' | 'sessionStorage') {
  const current = (globalThis as any)[name]
  if (current && typeof current.setItem === 'function') return
  const storage = new MemoryStorage()
  Object.defineProperty(globalThis, name, { configurable: true, value: storage })
  if (typeof window !== 'undefined') {
    Object.defineProperty(window, name, { configurable: true, value: storage })
  }
}

installStorage('localStorage')
installStorage('sessionStorage')

// jsdom does not implement matchMedia; Mantine uses it to detect color scheme
Object.defineProperty(window, 'matchMedia', {
  writable: true,
  value: (query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addListener: () => {}, // deprecated
    removeListener: () => {}, // deprecated
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false,
  }),
})

// Stub ResizeObserver used by Mantine ScrollArea and other components
class NoopResizeObserver {
  constructor(_callback: ResizeObserverCallback) {}
  observe(_target: Element) {}
  unobserve(_target: Element) {}
  disconnect() {}
}
;(globalThis as any).ResizeObserver = NoopResizeObserver as any

// jsdom does not implement scrollIntoView. Mantine's Combobox calls it when it
// opens a dropdown, so without this any test that opens a Select, Autocomplete
// or MultiSelect fails with "items[index]?.scrollIntoView is not a function" --
// an environment gap that reads like a component bug.
if (typeof Element.prototype.scrollIntoView !== 'function') {
  Element.prototype.scrollIntoView = function scrollIntoView() {}
}

// Stub WebSocket to avoid real connections during tests
class NoopWebSocket {
  url: string
  readyState = 1
  onopen: ((ev: any) => any) | null = null
  onmessage: ((ev: any) => any) | null = null
  onerror: ((ev: any) => any) | null = null
  onclose: ((ev: any) => any) | null = null
  constructor(url: string) {
    this.url = url
    setTimeout(() => this.onopen && this.onopen({} as any), 0)
  }
  send(_data: any) {}
  close() { this.readyState = 3 }
  addEventListener() {}
  removeEventListener() {}
}
;(globalThis as any).WebSocket = NoopWebSocket as any

beforeAll(() => server.listen())
afterEach(() => {
  server.resetHandlers()
  // Reset to 'unknown' rather than 'anonymous': a test that forgets to seed a
  // session should hit the default /api/me handler and be told it is logged
  // out, not silently inherit the previous test's answer.
  useSessionStore.setState({ user: null, status: 'unknown' })
})
afterAll(() => server.close())


// Mantine's autosize <Textarea> is a port of react-textarea-autosize, whose
// fonts-loaded listener calls `document.fonts.addEventListener`. jsdom has no
// `document.fonts`, so any lazy config component containing an autosize
// textarea (Lua, WASM, the advanced field editor) threw during render and
// simply never appeared — which read, in a test, as "the Lua editor does not
// exist". Stubbing it keeps autosize in the product and makes those components
// renderable here. ResizeObserver is stubbed alongside for the same reason.
if (!(document as any).fonts) {
  Object.defineProperty(document, 'fonts', {
    configurable: true,
    value: { ready: Promise.resolve(), addEventListener() {}, removeEventListener() {}, check: () => true },
  })
}
if (typeof (globalThis as any).ResizeObserver === 'undefined') {
  ;(globalThis as any).ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
}

// ---------------------------------------------------------------------------
// A console.error fails the test that caused it.
//
// React reports what it finds wrong with a page through console.error: a
// <div> inside a <p>, a list without keys, an unknown DOM prop, an update to
// an unmounted component. Those are UI defects, and a passing suite used to
// print them and carry on. Now they fail the test.
//
// Exempt: React's "not wrapped in act(...)" warning. It is about when a test
// asserts, not about the page, so it says nothing about what users see.
//
// A test that expects an error (an error boundary test, say) mocks
// console.error itself with vi.spyOn(console, 'error'), which replaces this
// wrapper for that test.
// ---------------------------------------------------------------------------
const IGNORED_CONSOLE_ERRORS = [/not wrapped in act\(/]
const realConsoleError = console.error
let consoleErrors: string[] = []

beforeEach(() => {
  consoleErrors = []
  console.error = (...args: unknown[]) => {
    const text = format(...args)
    if (!IGNORED_CONSOLE_ERRORS.some((re) => re.test(text))) consoleErrors.push(text)
    realConsoleError(...args)
  }
})

afterEach(() => {
  console.error = realConsoleError
  if (consoleErrors.length > 0) {
    const found = consoleErrors.map((e) => e.slice(0, 2000)).join('\n---\n')
    consoleErrors = []
    throw new Error(`console.error was called during this test:\n${found}`)
  }
})
