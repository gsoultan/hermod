import { apiFetch } from '@/api'

/** One line of a change capture pre-flight. */
export interface PreflightCheck {
  status: 'ok' | 'warn' | 'err'
  title: string
  detail?: string
  /** A command that fixes it, when there is one. */
  fix?: string
}

/** Whether a source's database is ready for change capture. */
export interface PreflightReport {
  engine: string
  checks: PreflightCheck[]
  /** A check failed: change capture would not work, or would harm the database. */
  blocking: boolean
}

interface SourceLike {
  type: string
  vhost?: string
  config?: Record<string, string | undefined>
}

const CHECKED = new Set(['postgres', 'mysql', 'mssql'])

/** Sources that capture changes from a database Hermod can check. */
export function wantsPreflight(s: SourceLike): boolean {
  return CHECKED.has(s.type) && s.config?.use_cdc !== 'false'
}

/** Checks the database the form's settings reach; null when there is nothing to check. */
export async function runPreflight(s: SourceLike): Promise<PreflightReport | null> {
  const config = Object.fromEntries(Object.entries(s.config ?? {}).filter(([, v]) => v !== '' && v != null))
  const res = await apiFetch('/api/sources/preflight', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ type: s.type, vhost: s.vhost, config }),
    silent: true,
  } as RequestInit)
  if (res.status === 204) return null
  return (await res.json()) as PreflightReport
}

/** Why Save is off, or '' when it is not. Polling needs none of the checks. */
export function saveBlockedReason(s: SourceLike, report: PreflightReport | null): string {
  if (!report?.blocking || !wantsPreflight(s)) return ''
  return 'A red check under “Ready for change capture?” would break change capture. Fix it and test again, or turn change capture off to save this source as polling.'
}
