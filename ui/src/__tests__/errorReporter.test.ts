import { http, HttpResponse } from 'msw'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { server, signInAs, signOut } from '../test/setupTests'
import {
  createErrorReporter,
  type UIErrorReport,
} from '@/lib/errorReporter'

/**
 * Nothing recorded the UI's own crashes: an error thrown while rendering, a
 * failed promise nobody awaited, or a window error showed in the browser's
 * console and nowhere else, so the first anyone knew was a user's report.
 * The reporter sends each to POST /api/ui-errors, where it is logged with its
 * stack and counted.
 */
describe('UI error reporter', () => {
  let received: UIErrorReport[]
  let headers: Headers[]

  beforeEach(() => {
    received = []
    headers = []
    signInAs()
    server.use(http.post('/api/ui-errors', async ({ request }) => {
      headers.push(request.headers)
      received.push(await request.json() as UIErrorReport)
      return new HttpResponse(null, { status: 204 })
    }))
  })
  afterEach(() => signOut())

  it('sends the error with its stack, where it was caught, and the page path without its query', async () => {
    const reporter = createErrorReporter({ location: { pathname: '/workflows/7', search: '?token=x' } as Location })
    const err = new TypeError('x is undefined')
    await reporter.report('uncaught', err, '\n    in Foo')

    expect(received).toHaveLength(1)
    expect(received[0]).toMatchObject({
      kind: 'uncaught',
      message: 'TypeError: x is undefined',
      component_stack: '\n    in Foo',
      path: '/workflows/7',
    })
    expect(received[0].stack).toContain('x is undefined')
  })

  it('sends the CSRF token the server requires on a POST', async () => {
    document.cookie = 'hermod_csrf=tok123'
    const reporter = createErrorReporter()
    await reporter.report('window', new Error('boom'))
    expect(headers[0].get('X-CSRF-Token')).toBe('tok123')
  })

  it('reports a thrown non-Error as text', async () => {
    const reporter = createErrorReporter()
    await reporter.report('rejection', { reason: 'nope' })
    expect(received[0].message).toBe('{"reason":"nope"}')
  })

  // A component that throws on every render would otherwise send a report per
  // render, for as long as the tab is open.
  it('sends the same error once', async () => {
    const reporter = createErrorReporter()
    const render = () => new Error('loop') // one throw site, as in a render loop
    await reporter.report('caught', render())
    await reporter.report('caught', render())
    await reporter.report('caught', render())
    expect(received).toHaveLength(1)
  })

  it('stops after a fixed number of reports per page load', async () => {
    const reporter = createErrorReporter({ maxReports: 3 })
    for (let i = 0; i < 6; i++) await reporter.report('caught', new Error(`e${i}`))
    expect(received.map((r) => r.message)).toEqual(['Error: e0', 'Error: e1', 'Error: e2'])
  })

  // The update flow already recovers from a page whose code was deleted by a
  // release (ChunkLoadFailed); that is expected after every deploy, not a bug.
  it('does not report a chunk that failed to load after an update', async () => {
    const reporter = createErrorReporter()
    await reporter.report('uncaught', new TypeError('Failed to fetch dynamically imported module: /assets/X.js'))
    expect(received).toHaveLength(0)
  })

  // The login and setup pages have no session to send with, and a reporter
  // that called apiFetch would have bounced the user to /login on the 401.
  it('holds reports while signed out and sends them after sign-in', async () => {
    signOut()
    const reporter = createErrorReporter()
    await reporter.report('window', new Error('before login'))
    expect(received).toHaveLength(0)

    signInAs()
    await reporter.flush()
    expect(received.map((r) => r.message)).toEqual(['Error: before login'])
  })

  it('never throws, even when the server cannot be reached', async () => {
    server.use(http.post('/api/ui-errors', () => HttpResponse.error()))
    const reporter = createErrorReporter()
    await expect(reporter.report('window', new Error('offline'))).resolves.toBeUndefined()
  })

  it('reports window errors and unhandled rejections once installed', async () => {
    const target = new EventTarget()
    const reporter = createErrorReporter()
    const uninstall = reporter.install(target as unknown as Window)

    const errorEvent = new Event('error') as ErrorEvent
    Object.defineProperty(errorEvent, 'error', { value: new Error('from window') })
    target.dispatchEvent(errorEvent)
    const rejection = new Event('unhandledrejection') as PromiseRejectionEvent
    Object.defineProperty(rejection, 'reason', { value: new Error('from promise') })
    target.dispatchEvent(rejection)
    await reporter.idle()
    uninstall()

    expect(received.map((r) => [r.kind, r.message])).toEqual([
      ['window', 'Error: from window'],
      ['rejection', 'Error: from promise'],
    ])
  })
})
