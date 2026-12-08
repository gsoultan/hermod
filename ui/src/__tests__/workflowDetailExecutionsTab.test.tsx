import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { vi } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import { ConfirmProvider } from '@/components/common/ConfirmProvider'
import { WorkflowDetailPage } from '@/pages/workflows/WorkflowDetailPage'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to: _to, params: _params, ...rest }: any) => <a {...rest}>{children}</a>,
  useParams: () => ({ id: 'wf-1' }),
  useNavigate: () => () => {},
  useSearch: () => ({}),
}))
// The canvas and the debugger are not what is under test, and both are heavy.
vi.mock('@/pages/workflows/WorkflowEditor/components/DetailFlowCanvas', () => ({ DetailFlowCanvas: () => null, toViewEdges: () => [] }))
vi.mock('@/pages/workflows/WorkflowDebugger', () => ({ WorkflowDebugger: () => null }))

function renderDetailPage() {
  return render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
        <ConfirmProvider>
          <WorkflowDetailPage />
        </ConfirmProvider>
      </QueryClientProvider>
    </MantineProvider>,
  )
}

const run = {
  run_id: 'run-1', workflow_id: 'wf-1', started_at: '2026-10-09T10:00:00Z', duration_ms: 5, status: 'succeeded',
  step_count: 1, error_count: 0, ai: { calls: 0, input_tokens: 0, output_tokens: 0 },
  steps: [{ node_id: 'src', node_type: 'source', timestamp: '2026-10-09T10:00:00Z', duration_ms: 5 }],
}

function useWorkflow() {
  server.use(
    http.get('/api/workflows/wf-1', () =>
      HttpResponse.json({ id: 'wf-1', name: 'Orders', vhost: 'default', active: false, nodes: [{ id: 'src', type: 'source', config: {} }], edges: [] }),
    ),
    http.get('/api/workflows/wf-1/executions', () => HttpResponse.json({ executions: [run] })),
    http.get('/api/workflows/wf-1/executions/run-1', () => HttpResponse.json(run)),
    http.get('/api/workflows/wf-1/proposals', () => HttpResponse.json({ data: [] })),
  )
}

describe('Workflow detail page: runs and proposals', () => {
  it('shows the run history and lets an editor replay', async () => {
    signInAs('Editor')
    useWorkflow()
    const user = userEvent.setup()
    renderDetailPage()

    await user.click(await screen.findByRole('tab', { name: /runs/i }))
    await user.click(await screen.findByRole('button', { name: /open run run-1/i }))
    expect(await screen.findByRole('button', { name: /^replay/i })).toBeInTheDocument()
  })

  it('does not offer Replay to a Viewer', async () => {
    signInAs('Viewer')
    useWorkflow()
    const user = userEvent.setup()
    renderDetailPage()

    await user.click(await screen.findByRole('tab', { name: /runs/i }))
    await user.click(await screen.findByRole('button', { name: /open run run-1/i }))
    await screen.findByRole('heading', { name: 'Run' })
    expect(screen.queryByRole('button', { name: /^replay/i })).toBeNull()
  })

  it('runs with input from the header and opens the run in Runs', async () => {
    signInAs('Editor')
    useWorkflow()
    server.use(
      http.post('/api/workflows/wf-1/run', () =>
        HttpResponse.json({ workflow_id: 'wf-1', run_id: 'run-1', status: 'completed', steps: [] }),
      ),
    )
    const user = userEvent.setup()
    renderDetailPage()

    await user.click(await screen.findByRole('button', { name: 'More test actions' }))
    await user.click(await screen.findByRole('menuitem', { name: /run with input/i, hidden: true }))
    fireEvent.change(await screen.findByRole('textbox', { name: /input message/i }), { target: { value: '{"a": 1}' } })
    await user.click(screen.getByRole('button', { name: /^run workflow/i }))
    await user.click(await screen.findByRole('button', { name: /open in runs/i }))

    expect(await screen.findByRole('tab', { name: /runs/i, selected: true })).toBeInTheDocument()
    expect(await screen.findByRole('heading', { name: 'Run' })).toBeInTheDocument()
  })

  it('calls out pending self-healing proposals and opens them for review', async () => {
    signInAs('Editor')
    useWorkflow()
    server.use(
      http.get('/api/workflows/wf-1/proposals', () =>
        HttpResponse.json({
          data: [{
            id: 'p-1', workflow_id: 'wf-1', kind: 'retry_policy', title: 'Retry longer', reason: 'Timeouts',
            patch: [{ op: 'replace', path: '/max_retries', before: 3, after: 6 }], status: 'pending', occurrences: 2,
            created_at: '2026-10-09T10:00:00Z', last_seen_at: '2026-10-09T10:00:00Z',
          }],
        }),
      ),
    )
    const user = userEvent.setup()
    renderDetailPage()

    expect(await screen.findByText(/1 self-healing fix is waiting for review/i)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: /review fixes/i }))
    expect(await screen.findByRole('tab', { name: /tuning/i, selected: true })).toBeInTheDocument()
    expect(await screen.findByText('Retry longer')).toBeInTheDocument()
  })

  it('does not offer Run with input to a Viewer', async () => {
    signInAs('Viewer')
    useWorkflow()
    renderDetailPage()
    await screen.findByText('Orders')
    await userEvent.click(screen.getByRole('button', { name: 'More test actions' }))
    await screen.findByRole('menuitem', { name: 'Run simulation', hidden: true })
    expect(screen.queryByRole('menuitem', { name: /run with input/i, hidden: true })).toBeNull()
  })
})
