import { useQuery } from '@tanstack/react-query'
import { apiFetch } from '@/api'
import { useNow } from '@/hooks/useNow'
import { useSessionStore } from '@/auth/session'
import type { Diagnosis } from '@/lib/diagnosis'
import type { Tone } from '@/components/rows'

/**
 * Activity › Errors: every problem across every flow, in one place.
 *
 * A problem is messages failing at one step (or sink) of one flow for one
 * cause, counted (internal/storage/workflow_errors.go). Asked Dec 2026: "do we
 * need to go through the workflows one by one to see the errors?" Before this
 * the answer was yes: a failure reached that flow's log, runs and dead
 * letters, and was summed nowhere.
 */

export interface WorkflowError {
  id: string
  vhost: string
  workflow_id: string
  node_id?: string
  sink_id?: string
  kind: 'messages' | 'stopped'
  cause_key: string
  headline: string
  error: string
  diagnosis?: Diagnosis
  count: number
  first_failed_at: string
  last_failed_at: string
  last_message_id?: string
  dead_lettered: boolean
  traced: boolean
  fixed_at?: string
  fixed_by?: string
  workflow_name: string
  step_name: string
  workflow_active: boolean
  workflow_status?: string
}

/** A problem that has not failed for this long reads as quiet. */
export const QUIET_AFTER_MS = 15 * 60 * 1000

export type ErrorStateKey = 'failing' | 'stopped' | 'running-again' | 'quiet' | 'fixed'

export interface ErrorState {
  key: ErrorStateKey
  label: string
  tone: Tone
}

const time = (iso: string) => new Date(iso).getTime()

const clock = (iso: string) =>
  new Date(iso).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })

const isRunning = (status?: string) => {
  const s = (status ?? '').toLowerCase()
  return s === 'running' || s === 'active'
}

/** Where a problem stands now. */
export function errorState(e: WorkflowError, now: Date): ErrorState {
  if (e.fixed_at) return { key: 'fixed', label: 'Marked fixed', tone: 'off' }
  if (e.kind === 'stopped') {
    return isRunning(e.workflow_status)
      ? { key: 'running-again', label: 'Running again', tone: 'ok' }
      : { key: 'stopped', label: 'Stopped', tone: 'err' }
  }
  if (now.getTime() - time(e.last_failed_at) < QUIET_AFTER_MS) {
    return { key: 'failing', label: 'Still failing', tone: 'err' }
  }
  return { key: 'quiet', label: `No failures since ${clock(e.last_failed_at)}`, tone: 'ok' }
}

/** Whether a problem asks someone to do something. */
export const needsFixing = (e: WorkflowError, now: Date) => {
  const k = errorState(e, now).key
  return k === 'failing' || k === 'stopped'
}

const RANK: Record<ErrorStateKey, number> = { failing: 0, stopped: 1, quiet: 2, 'running-again': 3, fixed: 4 }

/** What needs fixing first; within a state, the latest failure first. */
export function sortErrors(list: WorkflowError[], now: Date): WorkflowError[] {
  return [...list].sort((a, b) =>
    RANK[errorState(a, now).key] - RANK[errorState(b, now).key] || time(b.last_failed_at) - time(a.last_failed_at))
}

export interface ErrorsSummary {
  /** Flows with a problem still failing, by name, in list order. */
  failingFlows: string[]
  /** Flows stopped on an error and not running again. */
  stoppedFlows: string[]
  /** Messages counted on problems that failed since midnight. */
  messagesToday: number
  /** Problems that need fixing: what the badges count. */
  needsYou: number
}

export function errorsSummary(list: WorkflowError[], now: Date): ErrorsSummary {
  const midnight = new Date(now)
  midnight.setHours(0, 0, 0, 0)
  const failing = new Set<string>()
  const stopped = new Set<string>()
  let messagesToday = 0
  let needsYou = 0
  for (const e of sortErrors(list, now)) {
    const k = errorState(e, now).key
    if (k === 'failing') failing.add(e.workflow_name || e.workflow_id)
    if (k === 'stopped') stopped.add(e.workflow_name || e.workflow_id)
    if (k === 'failing' || k === 'stopped') needsYou++
    if (e.kind === 'messages' && !e.fixed_at && time(e.last_failed_at) >= midnight.getTime()) messagesToday += e.count
  }
  return { failingFlows: [...failing], stoppedFlows: [...stopped].filter((n) => !failing.has(n)), messagesToday, needsYou }
}

const plural = (n: number, one: string, many: string) => `${n.toLocaleString('en-US')} ${n === 1 ? one : many}`

const joinNames = (names: string[]) =>
  names.length <= 1 ? names.join('') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`

/** Home's one line about errors, or null when nothing fails. */
export function homeErrorLine(s: ErrorsSummary): { title: string; detail: string } | null {
  const f = s.failingFlows.length
  const st = s.stoppedFlows.length
  if (f === 0 && st === 0) return null
  const parts: string[] = []
  if (f > 0) parts.push(`${plural(f, 'flow', 'flows')} ${f === 1 ? 'is' : 'are'} failing`)
  if (st > 0) parts.push(f > 0 ? `${st} ${st === 1 ? 'has' : 'have'} stopped` : `${plural(st, 'flow', 'flows')} ${st === 1 ? 'has' : 'have'} stopped`)
  const names = joinNames([...s.failingFlows, ...s.stoppedFlows])
  const today = s.messagesToday > 0 ? ` ${plural(s.messagesToday, 'message', 'messages')} failed today.` : ''
  return { title: parts.join(', '), detail: `${names}.${today}` }
}

export const workflowErrorKeys = {
  list: (vhost: string, status: 'open' | 'all', days: number) => ['workflow-errors', vhost, status, days] as const,
}

/**
 * The problems of the selected vhost; refreshed every 30 seconds. Nothing is
 * asked before someone signs in: the sidebar's count is rendered on the
 * sign-in page too, and a 401 there sends the app back to sign-in, in a loop.
 */
export function useWorkflowErrors(vhost: string, status: 'open' | 'all' = 'open', days = 7) {
  const signedIn = useSessionStore((s) => s.status === 'authenticated')
  return useQuery({
    enabled: signedIn,
    queryKey: workflowErrorKeys.list(vhost, status, days),
    queryFn: async () => {
      const v = encodeURIComponent(vhost || 'all')
      const res = await apiFetch(`/api/workflow-errors?vhost=${v}&status=${status}&days=${days}`, { silent: true })
      if (!res.ok) return { data: [] as WorkflowError[], open: 0 }
      const body = (await res.json()) as { data?: WorkflowError[]; open?: number }
      return { data: Array.isArray(body.data) ? body.data : [], open: body.open ?? 0 }
    },
    refetchInterval: 30_000,
  })
}

/** How many problems need fixing now, for the sidebar and the tab. */
export function useErrorsNeedingYou(vhost: string): number {
  const { data } = useWorkflowErrors(vhost, 'open')
  const now = useNow(true, 30_000)
  return errorsSummary(data?.data ?? [], new Date(now)).needsYou
}
