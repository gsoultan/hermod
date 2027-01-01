/**
 * What the browser_robot editor knows about its steps. Every rule mirrors
 * internal/engine/registry/nodes/browser/config.go (what the engine accepts),
 * so the form flags what the engine would refuse.
 */

export type RobotAction =
  | 'goto' | 'click' | 'fill' | 'select' | 'press' | 'wait' | 'read' | 'read_table' | 'screenshot'

export interface RobotStep {
  action: RobotAction
  selector?: string
  /** Narrows the selector to the element showing this text. */
  text?: string
  value?: string
  url?: string
  key?: string
  /** The record field what is read is saved in. */
  as?: string
  attribute?: string
  /** The step that sends something: it waits for a person when approval is on. */
  submit?: boolean
  timeout?: string
}

export const ROBOT_ACTIONS: { value: RobotAction; label: string }[] = [
  { value: 'goto', label: 'Open a page' },
  { value: 'click', label: 'Click' },
  { value: 'fill', label: 'Fill in a field' },
  { value: 'select', label: 'Choose from a list' },
  { value: 'press', label: 'Press a key' },
  { value: 'wait', label: 'Wait for something' },
  { value: 'read', label: 'Read a value' },
  { value: 'read_table', label: 'Read a table' },
  { value: 'screenshot', label: 'Take a screenshot' },
]

/** pkg/browser Keys(). */
export const ROBOT_KEYS = [
  'Enter', 'Tab', 'Escape', 'Backspace', 'Delete', 'ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Space',
]

/** Defaults and ceilings the node cannot raise (config.go). */
export const ROBOT_LIMITS = {
  steps: 100,
  turns: { default: 15, cap: 40 },
  tokens: { default: 150_000, cap: 1_000_000 },
  timeout: { steps: '2m', goal: '5m', cap: '15m', capMs: 15 * 60_000 },
  wait: { default: '15s', cap: '2m' },
} as const

/** report.go ReportField and AnswerField: a step may not save over them. */
const RESERVED = ['browser_robot_run', 'browser_robot_answer']

/** The actions that can send something (config.go submits). */
export const canSubmit = (a: RobotAction) => a === 'click' || a === 'press' || a === 'select'

export const usesElement = (a: RobotAction) => !['goto', 'press', 'screenshot'].includes(a)

const isObject = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v)

/** The node's steps, kept as a list or as its JSON text. */
export function stepList(raw: unknown): { steps: RobotStep[]; error?: string } {
  let v = raw
  if (typeof v === 'string') {
    if (!v.trim()) return { steps: [] }
    try {
      v = JSON.parse(v)
    } catch {
      return { steps: [], error: 'The saved steps are not valid JSON.' }
    }
  }
  if (v == null) return { steps: [] }
  if (!Array.isArray(v)) return { steps: [], error: 'The saved steps are not a list.' }
  return { steps: v.filter(isObject) as unknown as RobotStep[] }
}

/** The allowed websites, kept as a list or as text split by commas or spaces. */
export function hostList(raw: unknown): string[] {
  if (Array.isArray(raw)) return raw.filter((h): h is string => typeof h === 'string' && h !== '')
  return typeof raw === 'string' ? raw.split(/[\s,]+/).filter(Boolean) : []
}

/** Whether a step fills in a password field (nodeclean.TypesPassword). */
export function typesPassword(s: RobotStep): boolean {
  return s.action === 'fill' && /passw|pwd|passphrase|otp/i.test(`${s.selector ?? ''} ${s.text ?? ''}`)
}

/** What a step still needs, by field (config.go step.check). */
export function stepErrors(s: RobotStep): Partial<Record<keyof RobotStep, string>> {
  const e: Partial<Record<keyof RobotStep, string>> = {}
  const missing = (v?: string) => !v?.trim()
  if (s.action === 'goto' && missing(s.url)) e.url = 'Enter the address to open.'
  if (usesElement(s.action) && missing(s.selector) && !(s.action === 'wait' && !missing(s.text))) {
    e.selector = s.action === 'wait' ? 'Enter an element, or the text to wait for.' : 'Enter the element to use.'
  }
  if (s.selector?.includes('{{')) e.selector = 'An element cannot use record fields. Put the field in the text it shows.'
  if (s.action === 'select' && missing(s.value)) e.value = 'Enter the option to choose.'
  if (s.action === 'press' && missing(s.key)) e.key = 'Choose a key.'
  if (s.action === 'read' || s.action === 'read_table') {
    const as = s.as?.trim() ?? ''
    if (!as) e.as = 'Enter the field to save it in.'
    else if (as.startsWith('_') || RESERVED.includes(as)) e.as = 'Hermod uses this field itself. Choose another name.'
  }
  return e
}

export interface ImportedRecording {
  steps: RobotStep[]
  hosts: string[]
  /** What the person should check, in plain words. */
  notes: string[]
}

/** A recorded selector is a string, or a list that walks into shadow roots. */
function pickSelector(groups: unknown): string {
  const paths = (Array.isArray(groups) ? groups : []).map((g) => (Array.isArray(g) ? g : [g]))
  const last = paths.map((p) => p[p.length - 1]).filter((s): s is string => typeof s === 'string')
  // The robot looks inside shadow roots itself, so the innermost part is enough.
  return last.find((s) => !/^(aria|text|xpath|pierce)\//.test(s))
    ?? last.find((s) => s.startsWith('pierce/'))?.slice('pierce/'.length)
    ?? last.find((s) => s.startsWith('xpath/'))
    ?? ''
}

/**
 * Turns a recording exported from Chrome's Recorder panel (JSON) into steps.
 * A recording holds whatever was typed, passwords included: those are left
 * out, so the person puts a secret there instead. Throws on anything else.
 */
export function importRecording(json: string): ImportedRecording {
  let doc: unknown
  try {
    doc = JSON.parse(json)
  } catch {
    throw new Error('This file is not JSON. In Chrome\'s Recorder, export the recording as a JSON file.')
  }
  if (!isObject(doc) || !Array.isArray(doc.steps)) {
    throw new Error('This file is not a Chrome recording. In Chrome\'s Recorder, export it as a JSON file.')
  }
  const steps: RobotStep[] = []
  const hosts = new Set<string>()
  const skipped = new Set<string>()
  let passwords = 0
  for (const raw of doc.steps) {
    if (!isObject(raw)) continue
    const type = String(raw.type)
    const selector = pickSelector(raw.selectors)
    if (raw.frame && Array.isArray(raw.frame) && raw.frame.length > 0) {
      skipped.add('steps inside a frame')
    } else if (type === 'navigate' && typeof raw.url === 'string') {
      try {
        const u = new URL(raw.url)
        if (u.protocol !== 'https:' && u.protocol !== 'http:') continue
        hosts.add(u.host)
        steps.push({ action: 'goto', url: raw.url })
      } catch { /* chrome://new-tab and the like: nothing to open */ }
    } else if ((type === 'click' || type === 'doubleClick') && selector) {
      steps.push({ action: 'click', selector })
    } else if (type === 'change' && selector) {
      const isList = /(^|[\s>])select\b/i.test(selector)
      const s: RobotStep = { action: isList ? 'select' : 'fill', selector, value: String(raw.value ?? '') }
      if (typesPassword(s)) {
        s.value = ''
        passwords++
      }
      steps.push(s)
    } else if (type === 'keyDown') {
      if (ROBOT_KEYS.includes(String(raw.key))) steps.push({ action: 'press', key: String(raw.key) })
    } else if (type === 'waitForElement' && selector) {
      steps.push({ action: 'wait', selector })
    } else if (!['setViewport', 'keyUp', 'scroll', 'hover', 'navigate'].includes(type)) {
      skipped.add(`"${type}" steps`)
    }
  }
  if (steps.length === 0) throw new Error('This recording has no steps a robot can repeat.')

  const notes: string[] = []
  // The last click after something was filled in is the likeliest to send it.
  // Marking it is the safe guess: a mark too many asks a person once more.
  const lastOf = (is: (s: RobotStep) => boolean) => steps.reduce((at, s, i) => (is(s) ? i : at), -1)
  const filled = lastOf((s) => s.action === 'fill' || s.action === 'select')
  const clicked = lastOf((s) => s.action === 'click' || s.key === 'Enter')
  const sends = filled >= 0 && clicked > filled ? clicked : -1
  if (sends >= 0) {
    steps[sends].submit = true
    notes.push(`Step ${sends + 1} is marked as the one that submits. Check that this is right.`)
  }
  if (passwords > 0) notes.push('Passwords were left out. Choose a secret for each one.')
  if (skipped.size > 0) notes.push(`Left out, because a robot cannot repeat them: ${[...skipped].join(', ')}.`)
  return { steps: steps.slice(0, ROBOT_LIMITS.steps), hosts: [...hosts], notes }
}
