/**
 * The browser_robot node's run record, as nodes/browser/report.go writes it
 * onto the message, and what approval.go adds for a reviewer.
 */

export interface RobotEntry {
  step: number
  /** step, model, approval_requested, approval_decision */
  kind: string
  action?: string
  title?: string
  text?: string
  error?: string
  url?: string
  ms?: number
}

export interface RobotRun {
  /** completed, failed, rejected, awaiting_approval or preview */
  status: string
  mode?: string
  entries: RobotEntry[]
  turns?: number
  usage?: { input_tokens?: number; output_tokens?: number }
  error?: string
}

export interface PendingSubmit {
  action: string
  mode?: string
  url?: string
  title?: string
  filled?: { field: string; value: string }[]
  /** Later steps that submit as well: one approval covers them. */
  then?: string[]
  /** Why the model wants to submit; goal mode only. */
  reason?: string
  /** A data: URL of the page as it stood. */
  picture?: string
}

/** node.go ReportField, PendingField and stateField. */
export const ROBOT_RUN_FIELD = 'browser_robot_run'
export const ROBOT_PENDING_FIELD = 'browser_robot_pending'
const ROBOT_STATE_FIELD = '_browser_robot_state'

const isObject = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v)

export function robotRun(data: unknown): RobotRun | null {
  if (!isObject(data)) return null
  // A change event keeps the fields a step adds in its row.
  const v = data[ROBOT_RUN_FIELD] ?? (isObject(data.after) ? data.after[ROBOT_RUN_FIELD] : undefined)
  return isObject(v) && typeof v.status === 'string' && Array.isArray(v.entries) ? (v as unknown as RobotRun) : null
}

export function pendingSubmit(data: unknown): PendingSubmit | null {
  const v = isObject(data) ? data[ROBOT_PENDING_FIELD] : undefined
  return isObject(v) && typeof v.action === 'string' ? (v as unknown as PendingSubmit) : null
}

/** A picture is drawn only when it is one: an image in the data itself, never an address to fetch. */
export const isPicture = (src: unknown): src is string => typeof src === 'string' && /^data:image\/(png|jpeg|webp);base64,/.test(src)

/** The message without what the robot keeps for itself or is shown above as a picture. */
export function withoutRobotState(data: Record<string, unknown> | undefined): Record<string, unknown> {
  const { [ROBOT_STATE_FIELD]: _state, [ROBOT_PENDING_FIELD]: _pending, ...rest } = data ?? {}
  return rest
}
