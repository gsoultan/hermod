/** The share of messages a workflow records step by step, as Select options. */
const RATES = [0, 0.01, 0.05, 0.1, 0.25, 1]

/** "1 in 100 messages" for 0.01, "Off" for 0, "Every message" for 1. */
export function traceSampleLabel(rate: number): string {
  if (rate <= 0) return 'Off'
  if (rate >= 1) return 'Every message'
  // Rounded to a tenth so 0.333 reads "33.3 in 100", not a float tail.
  return `${Math.round(rate * 1000) / 10} in 100 messages`
}

/**
 * The choices, plus the workflow's own rate when it is none of them: a rate
 * set through the API or by a suggested fix must still show as itself, not as
 * an empty field that saving would turn into something else.
 */
export function traceSampleOptions(current: number): { value: string; label: string }[] {
  const rates = RATES.includes(current) ? RATES : [...RATES, current].sort((a, b) => a - b)
  return rates.map((rate) => ({ value: String(rate), label: traceSampleLabel(rate) }))
}
