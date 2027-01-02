import { apiFetch } from '@/api'
import { ApiRequestError } from '@/lib/executions'
import { errorMessage, errorStatus } from '@/lib/errorFields';

/** A stretch of a source's change log that was gone before Hermod read it. */
export interface ChangesMissing {
  source_id?: string
  engine: string
  table?: string
  last_read: string
  oldest_kept: string
  last_read_at?: string
  oldest_kept_at?: string
  cause: string
  /** What keeps it from happening again, when the source knows better than retentionFix. */
  fix?: string
}

export type GapChoice = 'reread' | 'continue'

const base = (workflowId: string) => `/api/workflows/${encodeURIComponent(workflowId)}/changes-missing`

export const changesMissingKey = (workflowId: string) => ['changes-missing', workflowId] as const

async function call(url: string, init: RequestInit = {}): Promise<Response> {
  try {
    return await apiFetch(url, {
      ...init,
      headers: init.body ? { 'Content-Type': 'application/json' } : undefined,
      silent: true,
    })
  } catch (err) {
    throw new ApiRequestError(errorMessage(err) || 'The request failed.', errorStatus(err) ?? 0)
  }
}

/** The flow's unresolved gap, or null when nothing is missing (204). */
export async function getChangesMissing(workflowId: string, signal?: AbortSignal): Promise<ChangesMissing | null> {
  const res = await call(base(workflowId), { signal })
  return res.status === 204 ? null : ((await res.json()) as ChangesMissing)
}

/** Restarts the flow past the gap, re-reading the table first when asked. */
export async function resolveChangesMissing(workflowId: string, choice: GapChoice): Promise<void> {
  await call(`${base(workflowId)}/resolve`, { method: 'POST', body: JSON.stringify({ choice }) })
}

/** What stops this happening again, per engine: keep the log longer. */
export function retentionFix(engine: string): string {
  switch (engine) {
    case 'sqlserver':
    case 'mssql':
      return "Keep changes longer: EXEC sys.sp_cdc_change_job @job_type = 'cleanup', @retention = 10080 (minutes)."
    case 'postgres':
      return 'Keep the slot from being invalidated: raise max_slot_wal_keep_size, or keep the flow running.'
    case 'mysql':
    case 'mariadb':
      return 'Keep binary logs longer: SET PERSIST binlog_expire_logs_seconds = 604800.'
    case 'mongodb':
      return 'Keep the oplog longer: db.adminCommand({ replSetResizeOplog: 1, minRetentionHours: 168 }) on each member, and leave disk space for it.'
    case 'oracle':
      return "Keep archived redo longer: have the backup job delete only what is older, such as RMAN's DELETE ARCHIVELOG ALL COMPLETED BEFORE 'SYSDATE-7'."
    default:
      return "Keep the source's change log longer than the flow can be stopped."
  }
}

export function when(iso?: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}
