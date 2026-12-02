import { useQuery } from '@tanstack/react-query'
import { requestJson } from '@/lib/executions'

/**
 * When a workflow's cron sources fire next, read from
 * GET /api/workflows/{id}/schedule. Between runs the canvas counts down to the
 * next one instead of showing rates of 0/s.
 */
export interface SourceSchedule {
  node_id: string
  schedule: string
  /** RFC 3339: the next run, then the one after. */
  next_runs: string[]
  last_success_at?: string
  error?: string
}

export interface FlowScheduleResponse {
  schedules: SourceSchedule[]
  /** The server's clock when it answered. */
  now: string
}

export interface FlowSchedule {
  /** The workflow has a cron source: the canvas draws runs, not rates. */
  scheduled: boolean
  /** The soonest next run, Unix ms on the viewer's clock; null when none. */
  nextRunAt: number | null
  /** The run after it, which says how far apart runs are. */
  followingRunAt: number | null
  schedule: string | null
  error: string | null
  /** Reads the schedule again, once the next run is due. */
  refetch?: () => unknown
}

export const flowScheduleKey = (workflowId: string) => ['workflow-schedule', workflowId] as const

/**
 * Reads the answer onto the viewer's clock: the server says what time it is,
 * so a countdown stays right on a laptop whose clock is minutes off.
 */
export function toFlowSchedule(resp: FlowScheduleResponse | undefined, receivedAt: number): FlowSchedule {
  const list = resp?.schedules ?? []
  const skew = resp?.now ? receivedAt - Date.parse(resp.now) : 0
  const local = (s: string | undefined) => (s ? Date.parse(s) + (Number.isFinite(skew) ? skew : 0) : null)
  let best: SourceSchedule | null = null
  for (const s of list) {
    if (!s.next_runs.length) continue
    if (!best || Date.parse(s.next_runs[0]) < Date.parse(best.next_runs[0])) best = s
  }
  return {
    scheduled: list.length > 0,
    nextRunAt: local(best?.next_runs[0]),
    followingRunAt: local(best?.next_runs[1]),
    schedule: best?.schedule ?? list[0]?.schedule ?? null,
    error: list.find((s) => s.error)?.error ?? null,
  }
}

export function useFlowSchedule(workflowId: string | undefined) {
  const query = useQuery({
    queryKey: flowScheduleKey(workflowId ?? ''),
    enabled: !!workflowId && workflowId !== 'new',
    queryFn: async ({ signal }) => ({
      resp: await requestJson<FlowScheduleResponse>(`/api/workflows/${encodeURIComponent(workflowId!)}/schedule`, { signal }),
      receivedAt: Date.now(),
    }),
    refetchInterval: 60_000,
    staleTime: 30_000,
  })
  return { ...toFlowSchedule(query.data?.resp, query.data?.receivedAt ?? 0), refetch: query.refetch }
}

/**
 * "every 5 minutes" for the shapes that say it unambiguously, or the
 * expression itself. Read from the expression, never from the gap between two
 * next runs: "0 9 * * 1-5" is a day apart midweek and not every day.
 */
export function describeSchedule(expr: string | null): string | null {
  if (!expr) return null
  const e = expr.trim()
  const named: Record<string, string> = {
    '@hourly': 'every hour', '@daily': 'every day at midnight', '@midnight': 'every day at midnight',
    '@weekly': 'every week', '@monthly': 'every month', '@yearly': 'every year', '@annually': 'every year',
    '* * * * *': 'every minute', '0 * * * *': 'every hour',
  }
  if (named[e]) return named[e]
  const every = /^\*\/(\d+) \* \* \* \*$/.exec(e)
  if (every) return Number(every[1]) === 1 ? 'every minute' : `every ${every[1]} minutes`
  const hours = /^0 \*\/(\d+) \* \* \*$/.exec(e)
  if (hours) return Number(hours[1]) === 1 ? 'every hour' : `every ${hours[1]} hours`
  const at = /^@every (.+)$/.exec(e)
  if (at) return `every ${at[1]}`
  return e
}
