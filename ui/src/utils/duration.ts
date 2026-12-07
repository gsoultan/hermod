// Durations as Hermod's settings store them: a number and a unit, such as
// "100ms", "5s", "30m", "1h" or "2d". The server reads them with Go's
// time.ParseDuration plus a "d" for days, so a value written here is one it
// reads back the same.

export type DurationUnit = 'ms' | 's' | 'm' | 'h' | 'd'

export const DURATION_UNITS: { value: DurationUnit; label: string; ms: number }[] = [
  { value: 'ms', label: 'ms', ms: 1 },
  { value: 's', label: 'seconds', ms: 1000 },
  { value: 'm', label: 'minutes', ms: 60_000 },
  { value: 'h', label: 'hours', ms: 3_600_000 },
  { value: 'd', label: 'days', ms: 86_400_000 },
]

export const QUICK_DURATIONS = ['100ms', '1s', '5s', '30s', '1m', '5m', '30m', '1h']

const unitMs = (u: DurationUnit) => DURATION_UNITS.find((x) => x.value === u)!.ms

export interface DurationParts {
  value: number
  unit: DurationUnit
}

// Each part of a Go duration, such as "1h30m", or a single number and unit.
const PART = /(\d+(?:\.\d+)?)(ms|s|m|h|d)/g

// parseDuration reads text as milliseconds. It returns null for text that is
// not a duration, and for "d" when days are not allowed.
export function parseDuration(text: string, allowDays = true): number | null {
  const s = text.trim()
  if (s === '') return null
  let total = 0
  let consumed = 0
  for (const m of s.matchAll(PART)) {
    if (m.index !== consumed) return null
    const unit = m[2] as DurationUnit
    if (unit === 'd' && !allowDays) return null
    total += Number(m[1]) * unitMs(unit)
    consumed += m[0].length
  }
  return consumed === s.length ? total : null
}

// durationError says what is wrong with text, or returns null when it reads.
export function durationError(text: string, allowDays = true): string | null {
  if (text.trim() === '') return 'Enter a duration.'
  if (parseDuration(text, allowDays) !== null) return null
  const units = allowDays ? 'ms, s, m, h or d' : 'ms, s, m or h'
  return `"${text.trim()}" is not a duration. Write a number and a unit: ${units}, such as 5s or 30m.`
}

// splitDuration gives the number and unit to show for a stored value, in the
// largest unit that keeps the number whole.
export function splitDuration(text: string, allowDays = true): DurationParts | null {
  const ms = parseDuration(text, allowDays)
  if (ms === null) return null
  const units = [...DURATION_UNITS].reverse().filter((u) => allowDays || u.value !== 'd')
  for (const u of units) {
    if (ms >= u.ms && ms % u.ms === 0) return { value: ms / u.ms, unit: u.value }
  }
  return { value: ms, unit: 'ms' }
}

export function joinDuration(parts: DurationParts): string {
  return `${parts.value}${parts.unit}`
}

// humanDuration reads milliseconds as a short phrase: "100 ms", "6 s",
// "1 min 30 s", "2 h".
export function humanDuration(ms: number): string {
  if (ms < 1000) return `${Math.round(ms)} ms`
  if (ms < 60_000) {
    const s = ms / 1000
    return `${Number.isInteger(s) ? s : s.toFixed(1)} s`
  }
  if (ms < 3_600_000) {
    const m = Math.floor(ms / 60_000)
    const s = Math.round((ms % 60_000) / 1000)
    return s ? `${m} min ${s} s` : `${m} min`
  }
  if (ms < 86_400_000) {
    const h = Math.floor(ms / 3_600_000)
    const m = Math.round((ms % 3_600_000) / 60_000)
    return m ? `${h} h ${m} min` : `${h} h`
  }
  const d = Math.floor(ms / 86_400_000)
  const h = Math.round((ms % 86_400_000) / 3_600_000)
  return h ? `${d} d ${h} h` : `${d} d`
}

// retryWaits is the wait before each retry of a message given tries in all,
// as the engine waits them: the base wait times the retry's number, so the
// second retry waits twice as long as the first. The engine adds up to 20%
// jitter either way; these are the middle of it.
export function retryWaits(tries: number, baseMs: number): number[] {
  const out: number[] = []
  for (let j = 0; j < Math.max(0, tries - 1); j++) out.push((j + 1) * baseMs)
  return out
}
