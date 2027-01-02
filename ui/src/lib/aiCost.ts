import type { AIUsage } from '@/lib/executions'
import { requestJson } from '@/lib/executions'

/**
 * What AI calls cost, as Hermod's server works it out from the prices a vhost
 * sets on the AI budget page. Amounts arrive in millionths of the currency.
 */

/** registry.AIEstimate: the size of a call a preview would make, and its price. */
export interface AIEstimate {
  provider: string
  model: string
  input_tokens: number
  /** The cap on the answer; 0 for an embedding, which has none. */
  max_output_tokens: number
  /** The answer cache already holds this answer, so a run makes no call. */
  cached: boolean
  /** Whether the vhost has a price for the model. Without one the costs are 0 and mean nothing. */
  priced: boolean
  currency?: string
  min_cost_micros: number
  max_cost_micros: number
}

/** A preview of these nodes calls an AI provider, which the vhost pays for. */
const CALLS_AI = new Set(['ai_prompt', 'ai_extract', 'ai_summarize', 'ai_translate', 'ai_classify', 'ai_embed', 'ai_retrieve', 'ai_agent', 'mimir_ask'])

/** Nodes that make one call the editor can preview, so its size is known before it is made. */
const ESTIMABLE = new Set(['ai_prompt', 'ai_extract', 'ai_summarize', 'ai_translate', 'ai_embed'])

/** Whether previewing this node calls an AI provider: the node itself, or a step of a Pipeline. */
export function previewCallsAI(transType: string, config: Record<string, unknown> | undefined): boolean {
  if (CALLS_AI.has(transType)) return true
  if (transType !== 'pipeline' || typeof config?.steps !== 'string') return false
  try {
    const steps: unknown = JSON.parse(config.steps)
    return Array.isArray(steps) && steps.some((s) => CALLS_AI.has(s?.transType))
  } catch {
    return false
  }
}

export const canEstimate = (transType: string) => ESTIMABLE.has(transType)

export function estimateAI(
  body: { transformation: { type: string; config: unknown }; message: unknown; vhost?: string },
  signal?: AbortSignal,
): Promise<AIEstimate> {
  return requestJson<AIEstimate>('/api/transformations/estimate', { method: 'POST', body: JSON.stringify(body), signal })
}

/**
 * "1.25 USD", "0.00045 USD". One call often costs less than a cent, so an
 * amount that two decimals would show as 0.00 keeps two significant digits.
 */
export function formatMoney(amount: number, currency?: string): string {
  const text = amount > 0 && amount < 0.01
    ? amount.toLocaleString('en-US', { maximumSignificantDigits: 2, maximumFractionDigits: 20 })
    : amount.toFixed(2)
  return currency ? `${text} ${currency}` : text
}

export const formatMicros = (micros: number, currency?: string) => formatMoney(micros / 1e6, currency)

/**
 * What a run or step cost, or null when none of its calls had a price. When
 * only some had one, the total is what those cost: "at least".
 */
export function formatCost(ai: AIUsage | undefined | null): string | null {
  if (!ai?.priced_calls) return null
  const cost = formatMicros(ai.cost_micros ?? 0, ai.currency)
  return ai.priced_calls < ai.calls ? `at least ${cost}` : cost
}

/** "1 from cache", or null when no answer came from the answer cache. */
export const formatCacheHits = (ai: AIUsage | undefined | null): string | null =>
  ai?.cache_hits ? `${ai.cache_hits.toLocaleString('en-US')} from cache` : null

/**
 * The usage a previewed node added: the counters its result carries beyond
 * those of its input (genai/usage writes them on the message). Null when the
 * node made no call and used no kept answer.
 */
export function previewUsage(result: unknown, input: unknown): AIUsage | null {
  const meta = (v: unknown): Record<string, string> => {
    const m = Array.isArray(v) ? v[0] : v
    return (m as { metadata?: Record<string, string> } | null)?.metadata ?? {}
  }
  const after = meta(result)
  const before = meta(input)
  const added = (key: string) => Math.max(Number(after[key] ?? 0) - Number(before[key] ?? 0), 0) || 0
  const usage: AIUsage = {
    calls: added('_hermod_ai_calls'),
    input_tokens: added('_hermod_ai_input_tokens'),
    output_tokens: added('_hermod_ai_output_tokens'),
    priced_calls: added('_hermod_ai_priced_calls'),
    cost_micros: added('_hermod_ai_cost_micros'),
    currency: after['_hermod_ai_cost_currency'],
    cache_hits: added('_hermod_ai_cache_hits'),
  }
  return usage.calls || usage.cache_hits ? usage : null
}
