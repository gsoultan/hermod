import { render, screen, within } from '@testing-library/react'
import { MantineProvider } from '@mantine/core'
import { Position, ReactFlowProvider, type EdgeProps } from '@xyflow/react'
import type * as XYFlow from '@xyflow/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { detailNodeTypes } from '@/pages/workflows/WorkflowEditor/components/DetailFlowCanvas'
import { LiveEdge } from '@/pages/workflows/WorkflowEditor/components/LiveEdge'
import { RunStrip } from '@/pages/workflows/WorkflowEditor/live/RunStrip'
import { RunPanel } from '@/pages/workflows/WorkflowEditor/live/RunTimeline'
import { useWorkflowStore } from '@/pages/workflows/WorkflowEditor/store/useWorkflowStore'
import type { RunProgress } from '@/pages/workflows/WorkflowEditor/live/runProgress'
import type { FlowSchedule } from '@/lib/flowSchedule'

// A scheduled flow's canvas looked idle while it ran: every step said
// "1 processed" and every line "0/s", because a run whose steps take
// milliseconds finished between two status frames. The canvas now draws the
// run the engine records: which step is working, what each one did, the
// lines a record crossed, and between runs when the next one starts.

vi.mock('@xyflow/react', async (importOriginal) => {
  const actual = await importOriginal<typeof XYFlow>()
  return {
    ...actual,
    BaseEdge: (props: { id: string; style?: React.CSSProperties; 'data-run'?: string }) => (
      <path data-testid={`edge-${props.id}`} data-run={props['data-run']} />
    ),
    EdgeLabelRenderer: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  }
})

const wrap = (ui: React.ReactNode) =>
  render(
    <MantineProvider>
      <ReactFlowProvider>{ui}</ReactFlowProvider>
    </MantineProvider>,
  )

const NOW = Date.now()

const RUN: RunProgress = {
  run_id: 'r1',
  started_at: NOW - 8000,
  status: 'running',
  steps: {
    src: { state: 'done', started_at: NOW - 8000, duration_ms: 0 },
    lookup: { state: 'done', started_at: NOW - 7990, duration_ms: 84 },
    exec: { state: 'running', started_at: NOW - 1800, duration_ms: 0 },
    pay: { state: 'failed', started_at: NOW - 5000, duration_ms: 2100, error: 'deadlock detected' },
    other: { state: 'skipped', duration_ms: 0 },
  },
  edges: { 'e-src-lookup': 1, 'e-lookup-exec': 1 },
  typical_ms: 14_000,
}

const SCHEDULE: FlowSchedule = {
  scheduled: true,
  nextRunAt: NOW + 192_000,
  followingRunAt: NOW + 492_000,
  schedule: '*/5 * * * *',
  error: null,
}

const showRun = (run: RunProgress | null, extra: Record<string, unknown> = {}) =>
  useWorkflowStore.setState({
    workflowStatus: 'Running',
    statusFeedStale: false,
    testResults: null,
    runView: true,
    liveRun: run,
    shownRun: run,
    runReplay: null,
    nodeMetrics: { exec: 1 },
    nodeLatencies: { exec: 400e6 },
    nodeSamples: {},
    edgeFlows: {},
    ...extra,
  } as any)

afterEach(() => showRun(null, { runView: false, workflowStatus: 'Stopped' }))

const edgeProps = (id: string, source: string, target: string) =>
  ({ id, source, target, sourceX: 0, sourceY: 0, targetX: 100, targetY: 0, sourcePosition: Position.Right, targetPosition: Position.Left }) as unknown as EdgeProps

describe('a step card on a scheduled flow', () => {
  const Card = detailNodeTypes.transformation as any

  it('says the working step is running, with its timer, instead of "1 processed"', () => {
    showRun(RUN)
    const { container } = wrap(<Card id="exec" type="transformation" data={{ label: 'delete_sales_order_items · Exec' }} />)
    expect(container.querySelector('[data-run="running"]')).not.toBeNull()
    expect(screen.getByTestId('step-run-badge').textContent).toMatch(/^Running 1\.\d s$/)
    expect(screen.getByText('Usually ~400 ms')).toBeInTheDocument()
    expect(screen.queryByText('1 processed')).toBeNull()
  })

  it('says a done step took so long, a failed one why, and a skipped one that it will not run', () => {
    showRun(RUN)
    wrap(
      <>
        <Card id="lookup" type="transformation" data={{ label: 'Lookup' }} />
        <Card id="pay" type="transformation" data={{ label: 'Pay' }} />
        <Card id="other" type="transformation" data={{ label: 'Other' }} />
        <Card id="later" type="transformation" data={{ label: 'Later' }} />
      </>,
    )
    const badges = screen.getAllByTestId('step-run-badge').map((b) => b.textContent)
    expect(badges).toEqual(['✓ 84 ms', '✕Failed 2.1 s', 'Skipped', 'Waiting'])
    expect(screen.getByText('deadlock detected')).toBeInTheDocument()
  })

  it('keeps its counters on a streaming flow', () => {
    showRun(RUN, { runView: false })
    wrap(<Card id="exec" type="transformation" data={{ label: 'Exec' }} />)
    expect(screen.queryByTestId('step-run-badge')).toBeNull()
    expect(screen.getByText('1 processed')).toBeInTheDocument()
  })
})

describe('a line on a scheduled flow', () => {
  it('is crossed, crossing into the working step, or not taken, with what crossed it', () => {
    showRun(RUN)
    render(
      <MantineProvider>
        <svg>
          <LiveEdge {...edgeProps('e-src-lookup', 'src', 'lookup')} />
          <LiveEdge {...edgeProps('e-lookup-exec', 'lookup', 'exec')} />
          <LiveEdge {...edgeProps('e-lookup-other', 'lookup', 'other')} />
        </svg>
      </MantineProvider>,
    )
    expect(screen.getByTestId('edge-e-src-lookup').getAttribute('data-run')).toBe('crossed')
    expect(screen.getByTestId('edge-e-lookup-exec').getAttribute('data-run')).toBe('transit')
    expect(screen.getByTestId('edge-e-lookup-other').getAttribute('data-run')).toBe('nottaken')
    expect(screen.getByTestId('edge-chip-e-src-lookup').textContent).toBe('1 record')
    // No "0/s" anywhere on a scheduled flow.
    expect(document.body.textContent).not.toContain('/s')
  })
})

describe('the run strip', () => {
  it('says how far the run in progress is', () => {
    showRun(RUN)
    wrap(<RunStrip nodeIds={['src', 'lookup', 'exec', 'pay', 'other', 'later']} edges={[]} schedule={SCHEDULE} names={{}} />)
    const strip = screen.getByTestId('run-strip')
    expect(strip.getAttribute('data-state')).toBe('running')
    expect(strip.textContent).toContain('Run in progress')
    expect(strip.textContent).toContain('usually ~14.0 s')
    expect(within(strip).getByRole('img').getAttribute('aria-label')).toBe('2 done, 1 working, 1 failed, 1 skipped, 1 waiting')
  })

  it('counts down to the next run between runs, and sums up the last', () => {
    const last: RunProgress = { ...RUN, status: 'succeeded', finished_at: RUN.started_at + 14_200, steps: { src: RUN.steps.src, lookup: RUN.steps.lookup } }
    showRun(last)
    wrap(<RunStrip nodeIds={['src', 'lookup']} edges={[]} schedule={SCHEDULE} names={{}} />)
    const strip = screen.getByTestId('run-strip')
    expect(strip.textContent).toMatch(/Next run in 3m 1\ds/)
    expect(strip.textContent).toContain('every 5 minutes')
    expect(strip.textContent).toContain('succeeded in 14.2 s')
    expect(within(strip).getByRole('button', { name: /replay last run/i })).toBeInTheDocument()
  })

  it('names the step a failed last run stopped at', () => {
    const last: RunProgress = { ...RUN, status: 'failed', finished_at: RUN.started_at + 6000, steps: { pay: RUN.steps.pay } }
    showRun(last)
    wrap(<RunStrip nodeIds={['pay']} edges={[]} schedule={SCHEDULE} names={{ pay: 'delete_payments · Exec' }} />)
    const strip = screen.getByTestId('run-strip')
    expect(strip.getAttribute('data-state')).toBe('failed')
    expect(strip.textContent).toContain('failed at delete_payments · Exec: deadlock detected')
  })
})

describe('the run beside the canvas', () => {
  it('lists the steps in the order they ran, then what has not', () => {
    showRun(RUN)
    wrap(<RunPanel nodeIds={['later', 'other', 'exec', 'lookup', 'src', 'pay']} names={{ src: 'Source', lookup: 'Lookup', exec: 'Exec', pay: 'Pay', other: 'Other', later: 'Later' }} />)
    const names = Array.from(screen.getByRole('list', { name: 'Steps of this run' }).querySelectorAll('.nm')).map((n) => n.textContent)
    expect(names).toEqual(['Source', 'Lookup', 'Pay', 'Exec', 'Later', 'Other'])
  })
})
