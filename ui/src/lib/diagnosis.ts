/**
 * What Hermod found about why a step failed, laid out (hermod.Diagnosis):
 * what happened, the evidence, and what to do. It travels beside the step's
 * error, whose text stays one sentence for logs.
 */

export type DiagnosisKind = 'slow_query' | 'lock_wait' | 'no_answer' | 'connection_lost' | string

export type DiagnosisFactState = 'ok' | 'warn' | 'err'

export interface DiagnosisFact {
  label: string
  value: string
  state?: DiagnosisFactState
}

export type DiagnosisStepKind =
  | 'edit_query' | 'create_index' | 'raise_time_limit' | 'end_lock' | 'check_database' | 'note' | string

/** A query-plan finding with the change it proposes (hermod.PlanFinding). */
export interface DiagnosisFinding {
  rule: string
  severity: 'ok' | 'info' | 'warn'
  /** schema.name */
  table?: string
  title: string
  detail?: string
  /** The expression the query compares instead of a column, as PostgreSQL prints it. */
  expr?: string
  /** Existing indexes the query cannot use as written, as "name on column". */
  defeats?: string[]
  /** SQL for a person to review and run. Hermod never runs it. */
  proposal?: string
  /** A condition meaning the same as the query's, that an existing index can serve. */
  rewrite?: string
}

export interface DiagnosisStep {
  kind: DiagnosisStepKind
  title: string
  detail?: string
  /** The fix worth doing first. */
  best?: boolean
  /** Another way to the same end as the step before it. */
  alternative?: boolean
  findings?: DiagnosisFinding[]
}

export interface Diagnosis {
  kind: DiagnosisKind
  headline: string
  summary?: string
  facts?: DiagnosisFact[]
  steps?: DiagnosisStep[]
  details?: DiagnosisFact[]
}

/** How many pieces of SQL the diagnosis offers to copy. */
export function fixCount(d: Diagnosis): number {
  return (d.steps ?? []).reduce(
    (n, s) => n + (s.findings ?? []).filter((f) => f.proposal || f.rewrite).length, 0)
}

/** One line under a dead letter's headline: how many fixes, or the first step. */
export function diagnosisHint(d: Diagnosis): string {
  const n = fixCount(d)
  if (n > 0) return n === 1 ? '1 fix suggested' : `${n} fixes suggested`
  return d.steps?.[0]?.title ?? d.summary ?? ''
}
