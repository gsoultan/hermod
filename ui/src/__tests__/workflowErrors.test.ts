import { describe, expect, it } from 'vitest'
import { errorState, errorsSummary, homeErrorLine, sortErrors, type WorkflowError } from '@/lib/workflowErrors'

// Asked Dec 2026: "do we need to go through the workflows one by one to see
// the errors?" Activity › Errors lists every problem across all flows: one
// row per step and cause, counted, with what state it is in now.

const NOW = new Date('2026-12-01T10:00:00Z')

const base: WorkflowError = {
  id: 'e1', vhost: 'prod', workflow_id: 'wf-1', node_id: 'find-customer', kind: 'messages', cause_key: 'diagnosis:slow_query',
  headline: "The lookup's own query was too slow", error: 'timeout', count: 212,
  first_failed_at: '2026-12-01T09:41:00Z', last_failed_at: '2026-12-01T09:58:00Z',
  dead_lettered: true, traced: false, workflow_name: 'Invoice sync', step_name: 'Find customer', workflow_active: true, workflow_status: 'running',
}

describe('errorState', () => {
  it('is still failing while the last failure is recent', () => {
    expect(errorState(base, NOW)).toEqual({ key: 'failing', label: 'Still failing', tone: 'err' })
  })
  it('says when it went quiet', () => {
    const quiet = { ...base, last_failed_at: '2026-12-01T07:00:00Z' }
    expect(errorState(quiet, NOW).key).toBe('quiet')
    expect(errorState(quiet, NOW).tone).toBe('ok')
  })
  it('is stopped while the workflow is not running again', () => {
    const stopped = { ...base, kind: 'stopped' as const, workflow_status: 'error:refused', workflow_active: true }
    expect(errorState(stopped, NOW)).toMatchObject({ key: 'stopped', label: 'Stopped' })
    expect(errorState({ ...stopped, workflow_status: 'running' }, NOW).key).toBe('running-again')
  })
  it('is fixed once someone marked it', () => {
    expect(errorState({ ...base, fixed_at: '2026-12-01T09:59:00Z', fixed_by: 'gembit' }, NOW).key).toBe('fixed')
  })
})

describe('errorsSummary', () => {
  it('counts flows, not problems, and messages failed today', () => {
    const list = [
      base,
      { ...base, id: 'e2', node_id: 'other', count: 38 },
      { ...base, id: 'e3', workflow_id: 'wf-2', workflow_name: 'Order export', count: 500 },
      { ...base, id: 'e4', workflow_id: 'wf-3', workflow_name: 'Stock levels', kind: 'stopped' as const, workflow_status: 'error', count: 1 },
      { ...base, id: 'e5', workflow_id: 'wf-4', last_failed_at: '2026-12-01T01:00:00Z', count: 3 },
    ]
    const s = errorsSummary(list, NOW)
    expect(s.failingFlows).toEqual(['Invoice sync', 'Order export'])
    expect(s.stoppedFlows).toEqual(['Stock levels'])
    expect(s.messagesToday).toBe(212 + 38 + 500 + 3)
    expect(s.needsYou).toBe(4)
  })
})

describe('homeErrorLine', () => {
  it('says how many flows fail and stopped, naming them', () => {
    expect(homeErrorLine({ failingFlows: ['A', 'B', 'C'], stoppedFlows: ['D'], messagesToday: 753, needsYou: 4 }))
      .toEqual({ title: '3 flows are failing, 1 has stopped', detail: 'A, B, C and D. 753 messages failed today.' })
    expect(homeErrorLine({ failingFlows: ['A'], stoppedFlows: [], messagesToday: 1, needsYou: 1 }))
      .toEqual({ title: '1 flow is failing', detail: 'A. 1 message failed today.' })
    expect(homeErrorLine({ failingFlows: [], stoppedFlows: [], messagesToday: 0, needsYou: 0 })).toBeNull()
  })
})

describe('sortErrors', () => {
  it('puts what needs fixing first, latest failure first', () => {
    const quiet = { ...base, id: 'q', last_failed_at: '2026-12-01T05:00:00Z' }
    const stopped = { ...base, id: 's', kind: 'stopped' as const, workflow_status: 'error', last_failed_at: '2026-12-01T08:00:00Z' }
    const recent = { ...base, id: 'r', last_failed_at: '2026-12-01T09:59:00Z' }
    expect(sortErrors([quiet, stopped, base, recent], NOW).map((e) => e.id)).toEqual(['r', 'e1', 's', 'q'])
  })
})
