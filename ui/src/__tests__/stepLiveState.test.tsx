import { render, screen } from '@testing-library/react'
import { MantineProvider } from '@mantine/core'
import { ReactFlowProvider, type Node } from '@xyflow/react'
import { afterEach, describe, expect, it } from 'vitest'
import { advanceFlow } from '@/pages/workflows/WorkflowEditor/live/edgeFlow'
import { nodeLiveState, type LiveInputs } from '@/pages/workflows/WorkflowEditor/live/liveHealth'
import { detailNodeTypes } from '@/pages/workflows/WorkflowEditor/components/DetailFlowCanvas'
import { SinkNode } from '@/pages/workflows/WorkflowEditor/nodes/SourceSinkNodes'
import { useWorkflowStore } from '@/pages/workflows/WorkflowEditor/store/useWorkflowStore'

/**
 * On a streaming flow a healthy step used to look the same whether records were
 * passing through it or not: only the line into it moved, and only problems
 * coloured the card. Asked "why is the line blue but the node not blue or
 * green?", there was no answer on the card. Each step now says Active or Idle,
 * from the same per-line counts the lines are drawn from, so a step and its
 * lines always agree; a problem still wins.
 */
const T = 1_793_000_000_000
const moving = (rate: number, at = T) => advanceFlow(advanceFlow(undefined, 0, at - 1000), rate, at)
/** A line whose total last moved at `movedAt` and has stood still since. */
const stillSince = (movedAt: number, now = T) =>
  advanceFlow(advanceFlow(advanceFlow(undefined, 0, movedAt - 1000), 5, movedAt), 5, now)

const nodes = [
  { id: 'src', type: 'source', position: { x: 0, y: 0 }, data: { label: 'Webhook', ref_id: 'src-1' } },
  { id: 'cond', type: 'condition', position: { x: 0, y: 0 }, data: { label: 'Has table' } },
  { id: 'sql', type: 'transformation', position: { x: 0, y: 0 }, data: { label: 'Apply' } },
  { id: 'log', type: 'sink', position: { x: 0, y: 0 }, data: { label: 'Log', ref_id: 'snk-1' } },
  { id: 'memo', type: 'note', position: { x: 0, y: 0 }, data: {} },
] as Node[]
const edges = [
  { id: 'e1', source: 'src', target: 'cond' },
  { id: 'e2', source: 'cond', target: 'sql' },
  { id: 'e3', source: 'sql', target: 'log' },
]

const base = (over: Partial<LiveInputs> = {}): LiveInputs => ({
  nodes,
  edges,
  workflowStatus: 'running',
  statusFeedStale: false,
  edgeFlows: {},
  nodeErrorFlows: {},
  nodeBusy: {},
  nodeHeld: {},
  nodeLatencies: {},
  sourceStatus: 'running',
  sinkStatuses: { 'snk-1': 'running' },
  sinkCBStatuses: { 'snk-1': 'closed' },
  sinkBufferFill: { 'snk-1': 0 },
  ...over,
})

describe('a step\'s own state on a live streaming flow', () => {
  it('is Active on both ends of a moving line, Idle past a quiet one', () => {
    // The screenshot that started this: records reach the condition, none pass it.
    const s = base({ edgeFlows: { e1: moving(0.5), e2: stillSince(T - 10_000), e3: stillSince(T - 10_000) } })
    expect(nodeLiveState(s, 'src', T)).toEqual({ state: 'active', label: 'Active' })
    expect(nodeLiveState(s, 'cond', T)).toEqual({ state: 'active', label: 'Active' })
    expect(nodeLiveState(s, 'sql', T)).toEqual({ state: 'idle', label: 'Idle' })
    expect(nodeLiveState(s, 'log', T)).toEqual({ state: 'idle', label: 'Idle' })
  })

  it('is Active while a run is in flight, even before its line moves', () => {
    // A slow SQL call: nothing has left the step yet, but it is working.
    const s = base({ nodeBusy: { sql: { in_flight: 1, since_progress_ms: 2000 } } })
    expect(nodeLiveState(s, 'sql', T)?.state).toBe('active')
  })

  it('says how long it has been idle once that is a minute or more', () => {
    const s = base({ edgeFlows: { e2: stillSince(T - 30_000), e3: stillSince(T - 2 * 60_000 - 5000) } })
    // Under a minute the time would change every second; it says just Idle.
    expect(nodeLiveState(s, 'cond', T)?.label).toBe('Idle')
    // The newest movement on any of its lines counts: e2 moved 30s ago.
    expect(nodeLiveState(s, 'sql', T)?.label).toBe('Idle')
    expect(nodeLiveState(s, 'log', T)?.label).toBe('Idle 2m')
  })

  it('gives way to what is wrong with the step', () => {
    const failing = base({
      edgeFlows: { e2: moving(4), e3: moving(1) },
      nodeErrorFlows: { sql: moving(3) },
      sinkBufferFill: { 'snk-1': 0.84 },
    })
    expect(nodeLiveState(failing, 'sql', T)).toEqual({ state: 'error', label: 'Failing' })
    expect(nodeLiveState(failing, 'log', T)).toEqual({ state: 'warning', label: 'Behind' })
    const stopped = base({ sinkStatuses: { 'snk-1': 'error: disk full' } })
    expect(nodeLiveState(stopped, 'log', T)).toEqual({ state: 'error', label: 'Stopped' })
    const held = base({ nodeHeld: { sql: 2 } })
    expect(nodeLiveState(held, 'sql', T)).toEqual({ state: 'warning', label: 'Held' })
  })

  it('claims nothing while the flow is off or its feed is lost', () => {
    const flows = { e1: moving(10) }
    expect(nodeLiveState(base({ workflowStatus: 'Stopped', edgeFlows: flows }), 'src', T)).toBeNull()
    expect(nodeLiveState(base({ statusFeedStale: true, edgeFlows: flows }), 'src', T)).toBeNull()
  })

  it('has no state for a note, or a step that is not on the canvas', () => {
    expect(nodeLiveState(base(), 'memo', T)).toBeNull()
    expect(nodeLiveState(base(), 'gone', T)).toBeNull()
  })
})

const wrap = (ui: React.ReactNode) =>
  render(
    <MantineProvider>
      <ReactFlowProvider>{ui}</ReactFlowProvider>
    </MantineProvider>,
  )

const live = (extra: Record<string, unknown> = {}) =>
  useWorkflowStore.setState({
    nodes,
    edges,
    workflowStatus: 'Running',
    statusFeedStale: false,
    nodeMetrics: {},
    nodeErrorMetrics: {},
    nodeSamples: {},
    sinkStatuses: {},
    sinkCBStatuses: {},
    sinkBufferFill: {},
    nodeBusy: {},
    nodeHeld: {},
    nodeErrorFlows: {},
    nodeLatencies: {},
    edgeFlows: {},
    testResults: null,
    runView: false,
    ...extra,
  } as any)

afterEach(() => live({ workflowStatus: 'Stopped', nodes: [], edges: [] }))

describe('the state on a step card', () => {
  const DetailStep = detailNodeTypes.transformation as any

  it('marks an active step on the flow\'s page, and leaves an idle one plain', () => {
    live({ edgeFlows: { e1: moving(5, Date.now()) } })
    const { container } = wrap(
      <>
        <DetailStep id="cond" type="condition" data={{ label: 'Has table' }} />
        <DetailStep id="sql" type="transformation" data={{ label: 'Apply' }} />
      </>,
    )
    const [cond, sql] = container.querySelectorAll('.hermod-step')
    expect(cond.getAttribute('data-live')).toBe('active')
    expect(sql.getAttribute('data-live')).toBe('idle')
    expect(screen.getByLabelText('Step state: Active')).toBeInTheDocument()
    expect(screen.getByLabelText('Step state: Idle')).toBeInTheDocument()
  })

  it('marks the editor\'s card the same way', () => {
    live({ edgeFlows: { e3: moving(5, Date.now()) } })
    const { container } = wrap(<SinkNode id="log" data={{ label: 'Log', ref_id: 'snk-1' }} selected={false} />)
    expect(container.querySelector('.hermod-step')!.getAttribute('data-live')).toBe('active')
    expect(screen.getByLabelText('Step state: Active')).toBeInTheDocument()
  })

  it('shows no state on a stopped flow', () => {
    live({ workflowStatus: 'Stopped' })
    const { container } = wrap(<DetailStep id="sql" type="transformation" data={{ label: 'Apply' }} />)
    expect(container.querySelector('.hermod-step')!.hasAttribute('data-live')).toBe(false)
    expect(screen.queryByLabelText(/^Step state/)).toBeNull()
  })

  it('leaves a scheduled flow\'s run, and a simulation, to draw the card', () => {
    live({ edgeFlows: { e1: moving(5, Date.now()) }, runView: true })
    const { container, unmount } = wrap(<DetailStep id="cond" type="condition" data={{ label: 'Has table' }} />)
    expect(container.querySelector('.hermod-step')!.hasAttribute('data-live')).toBe(false)
    unmount()
    live({ edgeFlows: { e1: moving(5, Date.now()) }, testResults: [] })
    const again = wrap(<DetailStep id="cond" type="condition" data={{ label: 'Has table' }} />)
    expect(again.container.querySelector('.hermod-step')!.hasAttribute('data-live')).toBe(false)
  })
})
