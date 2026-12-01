import { useState } from 'react'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { Notifications } from '@mantine/notifications'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { server } from '../test/setupTests'
import { ConfirmProvider } from '@/components/common/ConfirmProvider'
import { ExecutionsPanel } from '@/pages/workflows/executions/ExecutionsPanel'

const WF = 'wf-1'

function execution(overrides: Record<string, unknown> = {}) {
  return {
    run_id: 'run-new',
    workflow_id: WF,
    started_at: '2026-10-09T10:00:00Z',
    duration_ms: 1250,
    status: 'succeeded',
    step_count: 2,
    error_count: 0,
    ai: { calls: 1, input_tokens: 120, output_tokens: 30 },
    steps: [
      { node_id: 'src', node_type: 'source', label: 'Orders webhook', timestamp: '2026-10-09T10:00:00Z', duration_ms: 1, ai: { calls: 0, input_tokens: 0, output_tokens: 0 } },
      { node_id: 'ai1', node_type: 'ai_prompt', label: 'Summarise', timestamp: '2026-10-09T10:00:01Z', duration_ms: 1200, ai: { calls: 1, input_tokens: 120, output_tokens: 30 } },
    ],
    ...overrides,
  }
}

function Harness({ canReplay }: { canReplay: boolean }) {
  const [run, setRun] = useState<string | null>(null)
  return <ExecutionsPanel workflowId={WF} canReplay={canReplay} selectedRunId={run} onSelectRun={setRun} />
}

function renderPanel(canReplay = true) {
  return render(
    <MantineProvider>
      <Notifications />
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
        <ConfirmProvider>
          <Harness canReplay={canReplay} />
        </ConfirmProvider>
      </QueryClientProvider>
    </MantineProvider>,
  )
}

describe('Workflow executions', () => {
  it('lists runs with status, duration and token totals, and pages to older runs', async () => {
    const befores: (string | null)[] = []
    server.use(
      http.get(`/api/workflows/${WF}/executions`, ({ request }) => {
        const url = new URL(request.url)
        befores.push(url.searchParams.get('before'))
        if (!url.searchParams.get('before')) {
          return HttpResponse.json({ executions: [execution()], next_before: '2026-10-09T09:59:59.123456789Z' })
        }
        return HttpResponse.json({ executions: [execution({ run_id: 'run-old', status: 'failed', error_count: 1, ai: { calls: 0, input_tokens: 0, output_tokens: 0 } })] })
      }),
    )
    const user = userEvent.setup()
    renderPanel()

    const row = (await screen.findByText('run-new')).closest('tr') as HTMLElement
    expect(within(row).getByText('Succeeded')).toBeInTheDocument()
    expect(within(row).getByText('1.25 s')).toBeInTheDocument()
    expect(within(row).getByText('120 in · 30 out')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /older runs/i }))
    expect(await screen.findByText('run-old')).toBeInTheDocument()
    expect(befores).toContain('2026-10-09T09:59:59.123456789Z')
    // The last page has no cursor, so there is nowhere older to go.
    expect(screen.getByRole('button', { name: /older runs/i })).toBeDisabled()

    await user.click(screen.getByRole('button', { name: /newer runs/i }))
    expect(await screen.findByText('run-new')).toBeInTheDocument()
  })

  it('shows a run with each step and its output', async () => {
    server.use(
      http.get(`/api/workflows/${WF}/executions`, () => HttpResponse.json({ executions: [execution()] })),
      http.get(`/api/workflows/${WF}/executions/run-new`, () =>
        HttpResponse.json(
          execution({
            steps: [
              { node_id: 'src', node_type: 'source', label: 'Orders webhook', timestamp: '2026-10-09T10:00:00Z', duration_ms: 1, ai: { calls: 0, input_tokens: 0, output_tokens: 0 }, output: { order_id: 'A-17' } },
              { node_id: 'snk', node_type: 'sink', timestamp: '2026-10-09T10:00:01Z', duration_ms: 3, error: 'connection refused', ai: { calls: 0, input_tokens: 0, output_tokens: 0 } },
            ],
          }),
        ),
      ),
    )
    const user = userEvent.setup()
    renderPanel()

    await user.click(await screen.findByRole('button', { name: /open run run-new/i }))

    expect(await screen.findByText('Orders webhook')).toBeInTheDocument()
    expect(screen.getByText(/"order_id": "A-17"/)).toBeInTheDocument()
    expect(screen.getByText('connection refused')).toBeInTheDocument()
    // A step whose node has no label is named by its id.
    expect(screen.getByText('snk')).toBeInTheDocument()
  })

  // A failed lookup's error used to fill the step card as one long sentence.
  it('lays out a failed step\'s diagnosis, with the raw error behind Technical details', async () => {
    const failed = {
      node_id: 'lk', node_type: 'db_lookup', label: 'Find invoice', timestamp: '2026-10-09T10:00:30Z', duration_ms: 30000,
      ai: { calls: 0, input_tokens: 0, output_tokens: 0 },
      error: "db_lookup: the time went on the lookup's own query: timeout: context deadline exceeded",
      diagnosis: {
        kind: 'slow_query', headline: "The lookup's own query was too slow",
        facts: [{ label: 'Database', value: 'Database answered in 3ms', state: 'ok' }],
        steps: [{ kind: 'raise_time_limit', title: 'Raise the time limit only if the query is meant to be this slow' }],
      },
    }
    server.use(
      http.get(`/api/workflows/${WF}/executions`, () => HttpResponse.json({ executions: [execution({ status: 'failed', error_count: 1 })] })),
      http.get(`/api/workflows/${WF}/executions/run-new`, () => HttpResponse.json(execution({ status: 'failed', error_count: 1, steps: [failed] }))),
    )
    const user = userEvent.setup()
    renderPanel()
    await user.click(await screen.findByRole('button', { name: /open run run-new/i }))
    const step = (await screen.findByText('Find invoice')).closest('li') as HTMLElement
    expect(within(step).getByText("The lookup's own query was too slow")).toBeInTheDocument()
    expect(within(step).getByText('Database answered in 3ms')).toBeInTheDocument()
    expect(within(step).queryByText(/context deadline exceeded/)).toBeNull()
    expect(within(step).getByRole('link', { name: /change its time limit/i })).toHaveAttribute('href', `/workflows/${WF}/edit`)
    await user.click(within(step).getByRole('button', { name: /technical details/i }))
    expect(within(step).getByText(/context deadline exceeded/)).toBeInTheDocument()
  })

  it('shows that a step waited its turn, and behind whom, without calling it a failure', async () => {
    const waited = {
      node_id: 'lk', node_type: 'db_lookup', label: "Yesterday's totals", timestamp: '2026-10-09T10:00:43Z', duration_ms: 43000,
      ai: { calls: 0, input_tokens: 0, output_tokens: 0 },
      wait: {
        for_ms: 42000,
        reason: 'db_lookup: no free connection to the database within 30s',
        holders: [
          { workflow_id: 'wf-report', workflow: 'Nightly report', node_id: 'n3', node: 'Store totals', kind: 'SQL step', running_ms: 25000 },
          { workflow_id: 'wf-x', kind: 'source poll', running_ms: 61000 },
        ],
      },
    }
    server.use(
      http.get(`/api/workflows/${WF}/executions`, () => HttpResponse.json({ executions: [execution({ wait_ms: 42000 })] })),
      http.get(`/api/workflows/${WF}/executions/run-new`, () => HttpResponse.json(execution({ wait_ms: 42000, steps: [waited] }))),
    )
    const user = userEvent.setup()
    renderPanel()

    const row = (await screen.findByText('run-new')).closest('tr') as HTMLElement
    expect(within(row).getByText(/42\.00 s waiting/)).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /open run run-new/i }))
    const step = (await screen.findByText("Yesterday's totals")).closest('li') as HTMLElement
    expect(within(step).getByLabelText('Waited')).toBeInTheDocument()
    expect(within(step).queryByLabelText('Failed')).toBeNull()
    expect(within(step).getByText(/Waited 42\.00 s for a free connection/)).toBeInTheDocument()
    expect(within(step).getByText(/Nightly report · Store totals/)).toBeInTheDocument()
    expect(within(step).getByText(/SQL step, running 25\.00 s/)).toBeInTheDocument()
    // A workflow the caller cannot see is not named.
    expect(within(step).getByText(/another workflow/)).toBeInTheDocument()
  })

  it('says why the queries a step waited behind were slow, and what would fix them', async () => {
    const waited = {
      node_id: 'lk', node_type: 'db_lookup', label: 'Customer type', timestamp: '2026-10-09T10:00:16Z', duration_ms: 16000,
      ai: { calls: 0, input_tokens: 0, output_tokens: 0 },
      wait: {
        for_ms: 15310,
        holders: [
          {
            workflow_id: 'wf-dwh', workflow: 'DWH Synchronize', node_id: 'n7', node: 'company_type_fact_full_updated', kind: 'SQL step', running_ms: 35430,
            verdict: 'It reads every row of public.company_type_fact.',
            findings: [{
              rule: 'seq_scan', severity: 'warn', table: 'public.company_type_fact', title: 'Reads the whole table',
              detail: 'No index on updated_at.', proposal: 'CREATE INDEX CONCURRENTLY ON public.company_type_fact (updated_at);',
            }],
          },
          {
            workflow_id: 'wf-sales', workflow: 'DWH Sales', node_id: 'n2', node: 'sales_fact_updated', kind: 'SQL step', running_ms: 8430,
            verdict: 'Its plan reaches every table through an index, so there is no index to add.',
          },
        ],
      },
    }
    server.use(
      http.get(`/api/workflows/${WF}/executions`, () => HttpResponse.json({ executions: [execution({ wait_ms: 15310 })] })),
      http.get(`/api/workflows/${WF}/executions/run-new`, () => HttpResponse.json(execution({ wait_ms: 15310, steps: [waited] }))),
    )
    const user = userEvent.setup()
    renderPanel()
    await user.click(await screen.findByRole('button', { name: /open run run-new/i }))
    const step = (await screen.findByText('Customer type')).closest('li') as HTMLElement

    // The finding says why; its verdict would only repeat it.
    expect(within(step).queryByText(/Why it is slow: It reads every row/)).toBeNull()
    expect(within(step).getByText('Reads the whole table')).toBeInTheDocument()
    expect(within(step).getByText(/CREATE INDEX CONCURRENTLY ON public\.company_type_fact \(updated_at\);/)).toBeInTheDocument()
    expect(within(step).getByRole('link', { name: /DWH Synchronize · company_type_fact_full_updated in the editor/i }))
      .toHaveAttribute('href', '/workflows/wf-dwh/edit')
    // A plan with nothing to change gets its verdict and no suggestion.
    expect(within(step).getByText(/there is no index to add/)).toBeInTheDocument()
    expect(within(step).queryByRole('link', { name: /DWH Sales/i })).toBeNull()
    expect(within(step).getByText('What would shorten the wait')).toBeInTheDocument()
    expect(within(step).getByText(/Add the suggested indexes/)).toBeInTheDocument()
    expect(within(step).getByText(/Run the long jobs apart/)).toBeInTheDocument()
  })

  it("shows what a waiting lookup's own plan says, with a link to edit it", async () => {
    const waited = {
      node_id: 'lk', node_type: 'db_lookup', label: 'Customer type', timestamp: '2026-10-09T10:00:16Z', duration_ms: 16000,
      ai: { calls: 0, input_tokens: 0, output_tokens: 0 },
      wait: {
        for_ms: 15310,
        self: {
          findings: [{
            rule: 'seq_scan', severity: 'warn', table: 'public.customer', title: 'Reads the whole table',
            detail: 'No index on code.', proposal: 'CREATE INDEX CONCURRENTLY ON public.customer (code);',
          }],
        },
        holders: [{ workflow_id: 'wf-dwh', workflow: 'DWH', node_id: 'n7', kind: 'SQL step', running_ms: 35430 }],
      },
    }
    server.use(
      http.get(`/api/workflows/${WF}/executions`, () => HttpResponse.json({ executions: [execution({ wait_ms: 15310 })] })),
      http.get(`/api/workflows/${WF}/executions/run-new`, () => HttpResponse.json(execution({ wait_ms: 15310, steps: [waited] }))),
    )
    const user = userEvent.setup()
    renderPanel()
    await user.click(await screen.findByRole('button', { name: /open run run-new/i }))
    const step = (await screen.findByText('Customer type')).closest('li') as HTMLElement

    expect(within(step).getByText(/This step's own query/)).toBeInTheDocument()
    expect(within(step).getByText(/CREATE INDEX CONCURRENTLY ON public\.customer \(code\);/)).toBeInTheDocument()
    expect(within(step).getByRole('link', { name: /Edit this step's query/i })).toHaveAttribute('href', `/workflows/${WF}/edit`)
    expect(within(step).getByText(/Add the suggested indexes/)).toBeInTheDocument()
  })

  it('hides Replay from a role that cannot run workflows', async () => {
    server.use(
      http.get(`/api/workflows/${WF}/executions`, () => HttpResponse.json({ executions: [execution()] })),
      http.get(`/api/workflows/${WF}/executions/run-new`, () => HttpResponse.json(execution())),
    )
    const user = userEvent.setup()
    renderPanel(false)

    await user.click(await screen.findByRole('button', { name: /open run run-new/i }))
    await screen.findByText('Summarise')
    expect(screen.queryByRole('button', { name: /^replay/i })).toBeNull()
  })

  it('replays a run only after confirmation, and opens the new run', async () => {
    let replays = 0
    server.use(
      http.get(`/api/workflows/${WF}/executions`, () => HttpResponse.json({ executions: [execution()] })),
      http.get(`/api/workflows/${WF}/executions/run-new`, () => HttpResponse.json(execution())),
      http.get(`/api/workflows/${WF}/executions/run-replayed`, () => HttpResponse.json(execution({ run_id: 'run-replayed' }))),
      http.post(`/api/workflows/${WF}/executions/run-new/replay`, () => {
        replays += 1
        return HttpResponse.json({ workflow_id: WF, run_id: 'run-replayed', status: 'completed', steps: [], replay_of: 'run-new' })
      }),
    )
    const user = userEvent.setup()
    renderPanel()

    await user.click(await screen.findByRole('button', { name: /open run run-new/i }))
    await user.click(await screen.findByRole('button', { name: /^replay/i }))
    // The confirmation says that sinks write again.
    expect(await screen.findByText(/sinks write again/i)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    await new Promise((r) => setTimeout(r, 30))
    expect(replays).toBe(0)

    await user.click(screen.getByRole('button', { name: /^replay/i }))
    await user.click(await screen.findByRole('button', { name: 'Replay run' }))
    await waitFor(() => expect(replays).toBe(1))
    expect(await screen.findByText(/run-replayed/, { selector: 'code' })).toBeInTheDocument()
  })

  it('explains a run that cannot be replayed', async () => {
    server.use(
      http.get(`/api/workflows/${WF}/executions`, () => HttpResponse.json({ executions: [execution()] })),
      http.get(`/api/workflows/${WF}/executions/run-new`, () => HttpResponse.json(execution())),
      http.post(`/api/workflows/${WF}/executions/run-new/replay`, () =>
        HttpResponse.json({ error: "This run's trace has no input recorded at a source node, so it cannot be replayed" }, { status: 409 }),
      ),
    )
    const user = userEvent.setup()
    renderPanel()

    await user.click(await screen.findByRole('button', { name: /open run run-new/i }))
    await user.click(await screen.findByRole('button', { name: /^replay/i }))
    await user.click(await screen.findByRole('button', { name: 'Replay run' }))
    expect(await screen.findByText(/no input recorded/i)).toBeInTheDocument()
  })

  it('says so when a workflow has no runs yet', async () => {
    server.use(http.get(`/api/workflows/${WF}/executions`, () => HttpResponse.json({ executions: [] })))
    renderPanel()
    expect(await screen.findByText(/no runs recorded yet/i)).toBeInTheDocument()
  })
})
