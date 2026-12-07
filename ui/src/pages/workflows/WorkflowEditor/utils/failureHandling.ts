import { humanDuration, parseDuration, retryWaits } from '@/utils/duration'
import { sourceUsesCDC } from '@/lib/sourceCdc'
import type { OnFailure } from '../store/useWorkflowStore'

/** The three choices for a message after its last try, in the order shown. */
export const FAILURE_CHOICES: { value: OnFailure; label: string; badge?: { text: string; color: string } }[] = [
  { value: 'dead_letter', label: 'Park it and keep going', badge: { text: 'Default', color: 'gray' } },
  { value: 'leave_on_source', label: 'Leave it on the source and keep going' },
  { value: 'pause', label: 'Pause the workflow', badge: { text: 'Keeps order', color: 'teal' } },
]

export interface TimelineStep {
  kind: 'try' | 'wait'
  label: string
}

/** The tries and waits of one message, as the engine spends them. */
export function failureTimeline(tries: number, retryInterval: string): TimelineStep[] {
  const base = parseDuration(retryInterval) ?? 0
  const waits = retryWaits(Math.max(1, tries), base)
  const steps: TimelineStep[] = [{ kind: 'try', label: 'Try 1' }]
  waits.forEach((w, i) => {
    steps.push({ kind: 'wait', label: `wait ${humanDuration(w)}` })
    steps.push({ kind: 'try', label: `Try ${i + 2}` })
  })
  return steps
}

/** How long the tries take in all, from the first to the last. */
export function giveUpAfter(tries: number, retryInterval: string): string {
  const base = parseDuration(retryInterval) ?? 0
  return humanDuration(retryWaits(Math.max(1, tries), base).reduce((a, b) => a + b, 0))
}

/** The sentence under the timeline, for the chosen outcome. */
export function failureSummary(mode: OnFailure, tries: number, retryInterval: string): string {
  const after = `Gives up after about ${giveUpAfter(tries, retryInterval)}`
  switch (mode) {
    case 'leave_on_source':
      return `${after} and leaves it on the source to come back after a restart. Later messages still go through.`
    case 'pause':
      return `${after} and pauses the workflow. Nothing after it is written, so order is kept.`
    default:
      return `${after}, keeps it on Dead Letters, and the source moves on.`
  }
}

const DATABASE_SOURCES = [
  'postgres', 'mysql', 'mssql', 'oracle', 'mongodb', 'yugabyte', 'mariadb', 'db2',
  'cassandra', 'scylladb', 'clickhouse', 'sqlite',
]

/** Whether a source streams a database's changes, where order matters most. */
export function isChangeStream(source: { type?: string; config?: Record<string, any> } | null | undefined): boolean {
  return !!source && DATABASE_SOURCES.includes(source.type ?? '') && sourceUsesCDC(source)
}

/** What a source keeps while the workflow is paused, for the warning. */
export function heldWhilePaused(source: { type?: string } | null | undefined): string {
  switch (source?.type) {
    case 'postgres':
    case 'yugabyte':
      return 'its replication slot keeps WAL on the database server, and it grows until someone retries or skips'
    case 'mysql':
    case 'mariadb':
      return 'the server must keep its binlog from this point, so check binlog retention covers how long a pause may last'
    default:
      return 'the source keeps everything after this message until someone retries or skips'
  }
}

/** The retry settings a sink keeps for itself, or null when it uses the workflow's. */
export function sinkRetryOverride(config: Record<string, any> | undefined): string | null {
  const tries = String(config?.max_retries ?? '').trim()
  const wait = String(config?.retry_interval ?? '').trim()
  if (!tries && !wait) return null
  const parts: string[] = []
  if (tries) parts.push(`${tries} ${tries === '1' ? 'try' : 'tries'}`)
  if (wait) parts.push(`${wait} wait`)
  return parts.join(', ')
}

/** A source's reconnect waits, as a list: "30s, 1m, 5m". */
export function reconnectWaits(config: Record<string, any> | undefined): string[] {
  const raw = String(config?.reconnect_intervals ?? config?.reconnect_interval ?? '').trim()
  return raw ? raw.split(',').map((s) => s.trim()).filter(Boolean) : []
}
