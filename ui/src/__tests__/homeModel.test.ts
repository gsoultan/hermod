import { describe, expect, it } from 'vitest'
import { EMPTY_STATS } from '@/hooks/useDashboardStream'
import { attentionItems, greeting, isFirstRun, statusLine, topProblems, versusAverage, downsample, worstLag } from '@/pages/home/homeModel'
import type { WorkflowError } from '@/lib/workflowErrors'

const NONE = { releases: 0, held: 0, requests: 0, total: 0 }

const wf = (over: Partial<{ id: string; name: string; active: boolean; status: string }>) => ({
  id: 'wf', name: 'Flow', active: true, status: 'running', ...over,
})

describe('greeting', () => {
  it('follows the clock and uses the first name', () => {
    expect(greeting(new Date('2026-10-29T08:00:00'), 'gembit')).toBe('Good morning, gembit')
    expect(greeting(new Date('2026-10-29T13:00:00'), 'gembit')).toBe('Good afternoon, gembit')
    expect(greeting(new Date('2026-10-29T19:00:00'), 'gembit')).toBe('Good evening, gembit')
    expect(greeting(new Date('2026-10-29T19:00:00'), undefined)).toBe('Good evening')
  })
})

describe('status line', () => {
  // The design's line: how many flows, how many run, how fast, figures only.
  it('says how many flows there are, how many run and how fast', () => {
    expect(statusLine({ ...EMPTY_STATS, active_workflows: 18, total_workflows: 21 }, 1184.4)).toBe('21 flows · 18 running · 1,184 events/s')
    expect(statusLine({ ...EMPTY_STATS, active_workflows: 1, total_workflows: 1 }, 0.4)).toBe('1 flow · 1 running · 0.4 events/s')
    expect(statusLine({ ...EMPTY_STATS, active_workflows: 0, total_workflows: 3 }, 0)).toBe('3 flows · 0 running · nothing moving')
  })
})

describe('trend', () => {
  it('thins an hour of samples to a sparkline, averaging each bucket', () => {
    expect(downsample([1, 3, 5, 7, 9, 11], 3)).toEqual([2, 6, 10])
    expect(downsample([1, 2], 30)).toEqual([1, 2])
  })

  it('compares a reading with its hour, and says steady when it is close', () => {
    expect(versusAverage(112, [100, 100, 100])).toEqual({ text: '+12% vs the last hour', tone: 'up' })
    expect(versusAverage(50, [100, 100])).toEqual({ text: '−50% vs the last hour', tone: 'down' })
    expect(versusAverage(101, [100, 100])).toEqual({ text: 'steady', tone: 'flat' })
    // Nothing moving now is said by the figure itself; −100% would only shout it.
    expect(versusAverage(0, [100, 100])).toBeNull()
    expect(versusAverage(10, [])).toBeNull()
    expect(versusAverage(10, [0, 0])).toBeNull()
  })
})

describe('worst lag', () => {
  it('names the running flow furthest behind, or nothing when none is', () => {
    const flows = [
      { id: 'a', name: 'Orders', active: true, total_lag: 12 },
      { id: 'b', name: 'Sensors', active: true, total_lag: 4100 },
      { id: 'c', name: 'Paused one', active: false, total_lag: 9999 },
    ]
    expect(worstLag(flows as never)).toEqual({ name: 'Sensors', lag: 4100 })
    expect(worstLag([{ id: 'a', name: 'Orders', active: true, total_lag: 0 }] as never)).toBeNull()
    expect(worstLag([])).toBeNull()
  })
})

describe('what needs you', () => {
  it('lists a stopped flow first, with the way to fix it', () => {
    const items = attentionItems({
      workflows: [wf({ id: 'a', name: 'Orders to warehouse', status: 'error' }), wf({ id: 'b', name: 'Billing sync' })],
      stats: EMPTY_STATS,
      deadLettersQueued: 0,
      waiting: NONE,
    })
    expect(items).toHaveLength(1)
    expect(items[0]).toMatchObject({
      tone: 'err',
      title: 'Orders to warehouse stopped',
      action: { label: 'Fix it', to: '/workflows/a' },
    })
  })

  // It said "A step failed", which sends a person looking for a broken step
  // when the cause is the source's log and the fix is a choice on the flow.
  it('says when a flow stopped because changes are missing from its source', () => {
    const [item] = attentionItems({
      workflows: [wf({ id: 'a', name: 'Orders to warehouse', status: 'error:changes_missing' })],
      stats: EMPTY_STATS,
      deadLettersQueued: 0,
      waiting: NONE,
    })
    expect(item).toMatchObject({
      tone: 'err',
      title: 'Orders to warehouse stopped: changes are missing',
      action: { label: 'Choose what to do', to: '/workflows/a' },
    })
    expect(item.detail).toMatch(/log no longer holds/)
  })

  it('counts dead letters, approvals and tripped sinks as things to do', () => {
    const items = attentionItems({
      workflows: [],
      stats: { ...EMPTY_STATS, circuit_breakers_open: 2, backpressure: 0.9 },
      deadLettersQueued: 12,
      waiting: { releases: 2, held: 3, requests: 1, total: 6 },
    })
    expect(items.map((i) => i.title)).toEqual([
      '2 releases waiting to go live',
      '1 connected environment asks to add a virtual host',
      '3 messages held for your approval',
      '12 messages are waiting in Dead letters',
      '2 sinks stopped accepting writes',
      'A sink buffer is 90% full',
    ])
    expect(items.map((i) => i.action.label)).toEqual(['Review', 'Review', 'Review', 'Retry them', 'See which', 'See which'])
    expect(items.slice(0, 3).map((i) => [i.action.to, i.action.search])).toEqual([
      ['/approvals', { tab: 'releases' }],
      ['/approvals', { tab: 'releases' }],
      ['/approvals', { tab: 'held' }],
    ])
  })

  it('says what each kind of approval does, so the two are not mixed up', () => {
    const [release, held] = attentionItems({
      workflows: [], stats: EMPTY_STATS, deadLettersQueued: 0, waiting: { releases: 1, held: 1, requests: 0, total: 2 },
    })
    expect(release.detail).toBe('Flow versions sent from another environment. They go live here when you approve.')
    expect(held.detail).toBe('An Approval step in a running flow holds it until someone lets it continue.')
  })

  it('is empty when everything runs', () => {
    expect(attentionItems({ workflows: [wf({})], stats: EMPTY_STATS, deadLettersQueued: 0, waiting: NONE })).toEqual([])
  })

  it('says one release, one message, one sink', () => {
    const items = attentionItems({ workflows: [], stats: { ...EMPTY_STATS, circuit_breakers_open: 1 }, deadLettersQueued: 1, waiting: { releases: 1, held: 1, requests: 0, total: 2 } })
    expect(items.map((i) => i.title)).toEqual([
      '1 release waiting to go live',
      '1 message held for your approval',
      '1 message is waiting in Dead letters',
      '1 sink stopped accepting writes',
    ])
  })
})

const NOW = new Date('2026-12-01T10:00:00')
const minutesAgo = (m: number) => new Date(NOW.getTime() - m * 60_000).toISOString()
const problem = (over: Partial<WorkflowError>): WorkflowError => ({
  id: 'e', vhost: 'default', workflow_id: 'wf', kind: 'messages', cause_key: 'text:x', headline: 'It failed', error: 'boom',
  count: 1, first_failed_at: minutesAgo(10), last_failed_at: minutesAgo(1), dead_lettered: false, traced: false,
  workflow_name: 'Flow', step_name: 'Step', workflow_active: true, workflow_status: 'running', ...over,
})

describe('errors on Home', () => {
  // Asked Dec 2026: "on home if I see the errors, what is the UI?" One row
  // says how many flows fail and opens Activity › Errors, instead of a row
  // per stopped flow that each led somewhere different.
  const errors = [
    problem({ id: 'e1', workflow_id: 'inv', workflow_name: 'Invoices to SAP', headline: 'SAP refused the connection', count: 214 }),
    problem({ id: 'e2', workflow_id: 'ord', workflow_name: 'Orders sync', headline: 'Lookup too slow', count: 3 }),
    problem({ id: 'e3', workflow_id: 'crm', workflow_name: 'CRM contacts', kind: 'stopped', workflow_status: 'error', last_failed_at: minutesAgo(30) }),
    // Quiet now, but its message still failed today: 214 + 3 + 1.
    problem({ id: 'e4', workflow_id: 'old', workflow_name: 'Quiet one', last_failed_at: minutesAgo(120) }),
  ]

  it('says it in one row that opens Activity › Errors', () => {
    const items = attentionItems({
      workflows: [wf({ id: 'crm', name: 'CRM contacts', status: 'error' })],
      stats: EMPTY_STATS, deadLettersQueued: 0, waiting: NONE, errors, now: NOW,
    })
    expect(items).toHaveLength(1)
    expect(items[0]).toMatchObject({
      key: 'errors',
      tone: 'err',
      title: '2 flows are failing, 1 has stopped',
      detail: 'Invoices to SAP, Orders sync and CRM contacts. 218 messages failed today.',
      action: { label: 'See the errors', to: '/activity', search: { tab: 'errors' } },
    })
  })

  it('still names a flow that stopped before Errors knew about it', () => {
    const items = attentionItems({
      workflows: [wf({ id: 'a', name: 'Orders to warehouse', status: 'error' })],
      stats: EMPTY_STATS, deadLettersQueued: 0, waiting: NONE, errors: [errors[0]], now: NOW,
    })
    expect(items.map((i) => i.title)).toEqual(['1 flow is failing', 'Orders to warehouse stopped'])
  })

  it('picks the top three problems to show under it', () => {
    expect(topProblems(errors, NOW).map((e) => e.id)).toEqual(['e1', 'e2', 'e3'])
    expect(topProblems([errors[3]], NOW)).toEqual([])
  })
})

describe('first run', () => {
  it('is the state before any connection or flow exists', () => {
    expect(isFirstRun({ ...EMPTY_STATS }, [])).toBe(true)
    expect(isFirstRun({ ...EMPTY_STATS, total_sources: 1 }, [])).toBe(false)
    expect(isFirstRun({ ...EMPTY_STATS }, [wf({})])).toBe(false)
  })
})
