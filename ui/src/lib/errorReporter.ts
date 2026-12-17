import { csrfToken } from '@/api'
import { isAuthenticated } from '@/auth/session'
import { isChunkLoadError, RUNNING_BUILD } from '@/lib/appUpdate'

/**
 * Sends the UI's own errors to the server (POST /api/ui-errors), which logs
 * each with its stack and counts them in hermod_ui_errors_total.
 *
 * Until this existed an error thrown while rendering, a promise nobody
 * awaited, or a window error showed in the browser's console and nowhere else.
 *
 * Everything here is best effort and must never throw: it runs inside React's
 * error callbacks and the window's error handlers, where a second error would
 * hide the first.
 */

/** Where an error was caught. Mirrors uiErrorKinds in the server. */
export type UIErrorKind = 'uncaught' | 'caught' | 'recoverable' | 'window' | 'rejection'

export interface UIErrorReport {
  kind: UIErrorKind
  message: string
  stack?: string
  component_stack?: string
  path: string
  build: string
}

export interface ErrorReporterOptions {
  /** Most reports one page load sends; a loop must not flood the server. */
  maxReports?: number
  /** Most reports held while signed out. */
  maxHeld?: number
  location?: Pick<Location, 'pathname'>
}

export interface ErrorReporter {
  report: (kind: UIErrorKind, error: unknown, componentStack?: string) => Promise<void>
  /** Send what was held while signed out. */
  flush: () => Promise<void>
  /** Listen for window errors and unhandled rejections; returns the undo. */
  install: (target: Window) => () => void
  /** Resolves once every report started so far has finished. */
  idle: () => Promise<void>
}

function describe(error: unknown): { message: string; stack?: string } {
  if (error instanceof Error) {
    return { message: `${error.name}: ${error.message}`, stack: error.stack }
  }
  if (typeof error === 'string') return { message: error }
  try {
    return { message: JSON.stringify(error) ?? String(error) }
  } catch {
    return { message: String(error) }
  }
}

/** The first frame of a stack that names a file position. */
function throwSite(stack: string | undefined): string {
  return stack?.split('\n').find((line) => /:\d+:\d+/.test(line))?.trim() ?? ''
}

export function createErrorReporter(options: ErrorReporterOptions = {}): ErrorReporter {
  const maxReports = options.maxReports ?? 20
  const maxHeld = options.maxHeld ?? 10
  const seen = new Set<string>()
  const held: UIErrorReport[] = []
  const pending = new Set<Promise<void>>()
  let sent = 0

  const track = (p: Promise<void>): Promise<void> => {
    pending.add(p)
    return p.finally(() => pending.delete(p))
  }

  async function post(report: UIErrorReport): Promise<void> {
    const headers: Record<string, string> = { 'Content-Type': 'application/json' }
    const token = csrfToken()
    if (token) headers['X-CSRF-Token'] = token
    try {
      // Not apiFetch: it signs the user out on a 401 and shows a toast on
      // failure, and neither may follow from reporting an error.
      await fetch('/api/ui-errors', {
        method: 'POST',
        credentials: 'include',
        // Survives the page unloading, as it does after many crashes.
        keepalive: true,
        headers,
        body: JSON.stringify(report),
      })
    } catch {
      // Unreachable server: nothing more to do, and nothing to throw.
    }
  }

  function enqueue(report: UIErrorReport): Promise<void> {
    if (sent >= maxReports) return Promise.resolve()
    if (!isAuthenticated()) {
      if (held.length < maxHeld) held.push(report)
      return Promise.resolve()
    }
    sent++
    return track(post(report))
  }

  const reporter: ErrorReporter = {
    report(kind, error, componentStack) {
      try {
        if (isChunkLoadError(error)) return Promise.resolve()
        const { message, stack } = describe(error)
        // Message and throw site: a render loop throws from one place, and
        // the frames above it can differ from render to render.
        const key = `${message}\n${throwSite(stack)}`
        if (seen.has(key)) return Promise.resolve()
        seen.add(key)
        const pathname = (options.location ?? globalThis.location)?.pathname ?? ''
        return enqueue({
          kind,
          message,
          stack,
          component_stack: componentStack,
          path: pathname,
          build: RUNNING_BUILD,
        })
      } catch {
        return Promise.resolve()
      }
    },

    async flush() {
      if (!isAuthenticated()) return
      const waiting = held.splice(0)
      await Promise.all(waiting.map(enqueue))
    },

    install(target) {
      const onError = (event: Event) => {
        const e = event as ErrorEvent
        void reporter.report('window', e.error ?? e.message)
      }
      const onRejection = (event: Event) => {
        void reporter.report('rejection', (event as PromiseRejectionEvent).reason)
      }
      target.addEventListener('error', onError)
      target.addEventListener('unhandledrejection', onRejection)
      return () => {
        target.removeEventListener('error', onError)
        target.removeEventListener('unhandledrejection', onRejection)
      }
    },

    async idle() {
      while (pending.size > 0) await Promise.all([...pending])
    },
  }
  return reporter
}

/** The app's reporter. */
export const errorReporter = createErrorReporter()

/**
 * Options for createRoot: React's three error callbacks report, and still log
 * to the console as React's defaults do, so a developer sees them as before.
 * Overriding onUncaughtError also stops React re-dispatching the error as a
 * window 'error' event, which would otherwise be reported a second time.
 */
export const rootErrorOptions = {
  onUncaughtError(error: unknown, info: { componentStack?: string }) {
    console.error(error)
    void errorReporter.report('uncaught', error, info.componentStack)
  },
  onCaughtError(error: unknown, info: { componentStack?: string }) {
    console.error(error)
    void errorReporter.report('caught', error, info.componentStack)
  },
  onRecoverableError(error: unknown, info: { componentStack?: string }) {
    console.warn(error)
    void errorReporter.report('recoverable', error, info.componentStack)
  },
}
