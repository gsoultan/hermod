import { apiFetch } from '@/api'
import { ApiRequestError } from '@/lib/executions'
import { errorMessage, errorStatus } from '@/lib/errorFields';

/** A workflow paused on a message that failed for good. */
export interface WorkflowHalt {
  id: string
  at: string
  node_id?: string
  sink_id?: string
  error: string
  attempts: number
  message_id?: string
  operation?: string
  table?: string
  schema?: string
  payload?: string
  truncated?: boolean
  editable?: boolean
  rows?: number
  decision?: { action: HaltAction; by?: string; at: string; edited?: boolean }
}

export type HaltAction = 'retry' | 'skip'

/** Answers the pause: retry, with an edited payload or not, or skip. */
export async function resolveHalt(workflowId: string, haltId: string, action: HaltAction, payload?: string): Promise<void> {
  const body: Record<string, unknown> = { halt_id: haltId, action }
  if (payload !== undefined) body.payload = payload
  try {
    await apiFetch(`/api/workflows/${encodeURIComponent(workflowId)}/halt/resolve`, {
      method: 'POST',
      body: JSON.stringify(body),
      headers: { 'Content-Type': 'application/json' },
      silent: true,
    })
  } catch (err) {
    throw new ApiRequestError(errorMessage(err) || 'The answer was not taken.', errorStatus(err) ?? 0)
  }
}

/** Where the failure happened, in words: "the sink orders-db", "step lookup". */
export function haltPlace(h: WorkflowHalt, names: (id: string) => string | undefined = () => undefined): string {
  if (h.sink_id) return `writing to ${names(h.sink_id) ?? h.sink_id}`
  if (h.node_id) return `at step ${names(h.node_id) ?? h.node_id}`
  return 'before it reached a sink'
}

/** The message, in words: "UPDATE on public.orders". */
export function haltMessage(h: WorkflowHalt): string {
  const table = [h.schema, h.table].filter(Boolean).join('.')
  const op = (h.operation || 'message').toUpperCase()
  const rows = h.rows && h.rows > 1 ? ` (${h.rows} rows written together)` : ''
  return `${op}${table ? ` on ${table}` : ''}${rows}`
}

/** What the typed confirmation must say before a skip. */
export const SKIP_CONFIRM_WORD = 'skip'

export function prettyPayload(text?: string): string {
  if (!text) return ''
  try {
    return JSON.stringify(JSON.parse(text), null, 2)
  } catch {
    return text
  }
}

/** Says what is wrong with an edited payload, or null when it is JSON. */
export function payloadError(text: string): string | null {
  try {
    JSON.parse(text)
    return null
  } catch (e) {
    return `Not valid JSON: ${errorMessage(e) ?? 'parse error'}`
  }
}
