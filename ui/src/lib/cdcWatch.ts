import { apiFetch } from '@/api'
import { requestJson } from '@/lib/executions'
import { pollsForRows } from '@/lib/polling'
import { sourceUsesCDC } from '@/lib/sourceCdc'
import type { Tone } from '@/components/rows'

/** cdcwatch.Engine */
export type CdcEngine = 'postgres' | 'sqlserver' | 'mysql' | 'mongodb' | 'oracle'
/** cdcwatch.Status */
export type CdcStatus = 'ok' | 'warn' | 'err'
/** cdcwatch.Kind */
export type CdcKind = 'logical_slot' | 'physical_slot' | 'capture_job' | 'capture_instance' | 'binlog_reader' | 'binlog_retention' | 'oplog' | 'archive_area' | 'redo_logs' | 'flow_place'
/** cdcwatch.State */
export type CdcState = 'reading' | 'idle' | 'unread' | 'behind' | 'at_risk' | 'lost' | 'stopped' | 'other' | 'filling' | 'full' | 'off'

export interface CdcOwner { source_id: string; source_name: string; workflow_id?: string; workflow_name?: string; active: boolean }

/** cdcwatch.Blocker: the transaction that keeps a slot from moving on. */
export interface CdcBlocker {
  kind: 'session' | 'prepared'
  pid?: number
  gid?: string
  user?: string
  app?: string
  database?: string
  state?: string
  /** -1 when PostgreSQL hides it from Hermod's role. */
  open_seconds: number
}

/** One thing on a database that keeps change log for a reader. */
export interface CdcHolder {
  kind: CdcKind
  name: string
  state: CdcState
  status: CdcStatus
  /** Worth interrupting someone for: it reaches Home and the alerts. */
  alert: boolean
  hermod: boolean
  orphan: boolean
  owners?: CdcOwner[]
  client?: string
  database?: string
  held_bytes: number
  limit_bytes: number
  unread_seconds: number
  /** Until the server starts deleting changes a flow has not read; -1 when it cannot be told, 0 for any moment. */
  left_seconds: number
  reason: string
  /** A command for a person to run; Hermod never runs it. */
  fix?: string
  caution?: string
  facts?: { label: string; value: string }[]
  /** Set when a transaction, not the reader, is why the slot holds log. */
  blocked_by?: CdcBlocker
}

export interface CdcReport {
  engine: CdcEngine
  holders: CdcHolder[]
  unread: number
  behind: number
  held_bytes: number
  notes?: string[]
  limited?: string
  checked_at: string
}

export interface CdcSourceRef { id: string; name: string; type: string; vhost: string }

/** The latest check of one database. */
export interface CdcEntry {
  key: string
  engine: CdcEngine
  sources: CdcSourceRef[]
  report?: CdcReport
  error?: string
  checked_at: string
}

export interface CdcWatchSettings { off: boolean; stale_minutes: number; warn_gb: number; interval_minutes: number }

/** What the background watch found, for every database the caller may see. */
export function cdcWatchList(): Promise<CdcEntry[]> {
  return requestJson<CdcEntry[]>('/api/cdc-watch')
}

/** Checks the source's database now. It only reads. */
export function checkSourceCdc(sourceId: string): Promise<CdcEntry> {
  return requestJson<CdcEntry>(`/api/sources/${encodeURIComponent(sourceId)}/cdc-check`, { method: 'POST' })
}

export function getCdcWatchSettings(): Promise<CdcWatchSettings> {
  return requestJson<CdcWatchSettings>('/api/cdc-watch/settings')
}

export async function saveCdcWatchSettings(s: CdcWatchSettings): Promise<void> {
  await apiFetch('/api/cdc-watch/settings', { method: 'PUT', body: JSON.stringify(s), headers: { 'Content-Type': 'application/json' } })
}

const engines: Record<string, CdcEngine> = { postgres: 'postgres', mssql: 'sqlserver', mysql: 'mysql', mariadb: 'mysql', mongodb: 'mongodb' }

/**
 * The engine the watch checks a source with, or null for one it cannot.
 * Oracle counts only when it reads the redo logs with LogMiner.
 */
export function cdcEngineOf(sourceType?: string, config?: Record<string, unknown>): CdcEngine | null {
  if (sourceType === 'oracle') return sourceUsesCDC({ config }) && !pollsForRows({ type: 'oracle', config }) ? 'oracle' : null
  return (sourceType && engines[sourceType]) || null
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

/** Sizes as the server words them (cdcwatch.bytesText). */
export function bytesText(n: number): string {
  if (n < 1024) return `${n} B`
  let f = n
  for (const u of ['KB', 'MB', 'GB', 'TB']) {
    f /= 1024
    if (f < 1024 || u === 'TB') return f >= 100 ? `${Math.round(f)} ${u}` : `${f.toFixed(1)} ${u}`
  }
  return ''
}

/** Durations as the server words them (cdcwatch.durationText). */
export function durationText(seconds: number): string {
  const of = (size: number, one: string) => plural(Math.floor(seconds / size), one, `${one}s`)
  if (seconds >= 48 * 3600) return of(86400, 'day')
  if (seconds >= 2 * 3600) return of(3600, 'hour')
  if (seconds >= 120) return of(60, 'minute')
  return of(1, 'second')
}

/** cdcwatch.placeHeadline: only flows reading this one source are affected, so it is named alone. */
function placeHeadline(h: CdcHolder): string {
  if (h.state === 'lost') return `${h.name}: changes were deleted before they were read`
  if (h.left_seconds < 0) return `${h.name}: changes not read yet may be deleted soon`
  if (h.left_seconds < 1) return `${h.name}: changes not read yet can be deleted at any moment`
  return `${h.name}: changes not read yet start to be deleted in about ${durationText(h.left_seconds)}`
}

/** cdcwatch.databaseLabel */
export function databaseLabel(e: CdcEntry): string {
  const names = e.sources.map((s) => s.name)
  if (names.length === 0) return 'A source database'
  if (names.length > 2) return `${names[0]} (and ${names.length - 1} more sources)`
  return names.join(' / ')
}

/** cdcwatch.percentOf: rounded down, so 100% is only said of something full. */
function percentFull(h: CdcHolder): number {
  return h.limit_bytes > 0 ? Math.floor((h.held_bytes / h.limit_bytes) * 100) : 0
}

/** cdcwatch.Headline: the alert's title and the Home row say the same. */
export function headline(label: string, h: CdcHolder): string {
  if (h.kind === 'flow_place') return placeHeadline(h)
  if (h.kind === 'capture_job' && h.state === 'stopped') return `${label}: the SQL Server capture job is not running`
  if (h.state === 'filling') return `${label}: the Oracle archive area is ${percentFull(h)}% full`
  if (h.state === 'full') return `${label}: Oracle cannot write its archived redo`
  if (h.state === 'lost') return `${label}: replication slot "${h.name}" can no longer be read`
  if (h.state === 'behind' && h.blocked_by) return `${label}: an open transaction keeps ${bytesText(Math.max(h.held_bytes, 0))} of change log`
  if (h.state === 'behind') return `${label}: "${h.name}" is behind, holding ${bytesText(Math.max(h.held_bytes, 0))} of change log`
  if (h.held_bytes > 0) return `${label} is holding ${bytesText(h.held_bytes)} of change log nobody reads`
  return `${label}: "${h.name}" keeps change log nobody reads`
}

const alerts = (e?: CdcEntry) => e?.report?.holders.filter((h) => h.alert) ?? []

/**
 * The Home rows: one per database with something worth interrupting for,
 * naming its worst problem (the server sorts worst first). A database the
 * watch could not reach raises none; it shows elsewhere as a failing source.
 */
export function cdcAttention(entries: CdcEntry[]) {
  return entries.flatMap((e) => {
    const found = alerts(e)
    if (found.length === 0 || e.sources.length === 0) return []
    const [worst, ...rest] = found
    const more = rest.length ? ` ${plural(rest.length, 'more problem', 'more problems')} on this database.` : ''
    return [{
      key: `cdc-${e.key}`,
      tone: (worst.status === 'err' ? 'err' : 'warn') as Tone,
      title: headline(databaseLabel(e), worst),
      detail: `${worst.reason}${more}`,
      action: { label: 'Review', to: `/sources/${e.sources[0].id}/edit`, search: { tab: 'diagnosis' } },
    }]
  })
}

/** The entries with a source in vhost; 'all' keeps every one. */
export function inVHost(entries: CdcEntry[] | undefined, vhost: string): CdcEntry[] {
  const all = entries ?? []
  return vhost === 'all' ? all : all.filter((e) => e.sources.some((s) => s.vhost === vhost))
}

/** The latest check of the database a source is on. */
export function entryFor(entries: CdcEntry[] | undefined, sourceId: string): CdcEntry | undefined {
  return entries?.find((e) => e.sources.some((s) => s.id === sourceId))
}

/** The badge a source carries in Connections, or null when nothing needs attention. */
export function cdcBadge(e?: CdcEntry): { tone: Tone; label: string } | null {
  const found = alerts(e)
  if (found.length === 0) return null
  const tone: Tone = found.some((h) => h.status === 'err') ? 'err' : 'warn'
  if (found.some((h) => h.kind === 'capture_job' && h.state === 'stopped')) return { tone, label: 'Capture job stopped' }
  if (found.some((h) => h.state === 'full')) return { tone, label: 'Archive area full' }
  if (found.some((h) => h.state === 'filling')) return { tone, label: 'Archive area filling up' }
  if (found.some((h) => h.state === 'lost')) return { tone, label: 'Change log lost' }
  if (found.some((h) => h.state === 'at_risk')) return { tone, label: 'Unread changes at risk' }
  const unread = found.filter((h) => h.state === 'unread').length
  if (unread > 0) return { tone, label: plural(unread, 'change log nobody reads', 'change logs nobody reads') }
  if (found.every((h) => h.blocked_by)) return { tone, label: 'Open transaction keeps change log' }
  return { tone, label: 'Change capture behind' }
}
