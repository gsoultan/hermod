import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { FailureHandlingPanel } from '@/pages/workflows/WorkflowEditor/components/FailureHandlingPanel'
import { useWorkflowStore } from '@/pages/workflows/WorkflowEditor/store/useWorkflowStore'

const sources = [{ id: 's-pg', name: 'orders-cdc', type: 'postgres', config: { reconnect_intervals: '30s,1m' } }]
const sinks = [{ id: 'k-1', name: 'warehouse', type: 'postgres', config: { max_retries: '3', retry_interval: '1s' } }]

function renderIt() {
  const rootRoute = createRootRoute({ component: () => <FailureHandlingPanel sources={sources} sinks={sinks} /> })
  const router = createRouter({ routeTree: rootRoute, history: createMemoryHistory({ initialEntries: ['/'] }) })
  return render(<MantineProvider><RouterProvider router={router as any} /></MantineProvider>)
}

beforeEach(() => {
  useWorkflowStore.setState({
    nodes: [
      { id: 'src', type: 'source', position: { x: 0, y: 0 }, data: { ref_id: 's-pg' } },
      { id: 'out', type: 'sink', position: { x: 0, y: 0 }, data: { ref_id: 'k-1' } },
    ] as any,
    onFailure: 'dead_letter', deadLetters: true, maxRetries: 4, retryInterval: '1s', prioritizeDLQ: true,
  })
})

describe('FailureHandlingPanel', () => {
  it('says what happens after the last try, and follows the choice', async () => {
    renderIt()
    expect(await screen.findByTestId('failure-summary')).toHaveTextContent('Gives up after about 6 s, keeps it on Dead Letters, and the source moves on.')
    await userEvent.click(screen.getByRole('radio', { name: /Pause the workflow/ }))
    expect(screen.getByTestId('failure-summary')).toHaveTextContent('pauses the workflow. Nothing after it is written, so order is kept.')
    expect(useWorkflowStore.getState().onFailure).toBe('pause')
    expect(screen.getByText(/replication slot keeps WAL/)).toBeInTheDocument()
  })

  // A change stream is where one row's changes overtaking each other hurts.
  it('suggests pausing for a change stream until it is chosen', async () => {
    renderIt()
    expect(await screen.findByTestId('cdc-hint')).toHaveTextContent(/orders-cdc streams database changes/)
  })

  it('shows sink overrides and the source reconnect waits', async () => {
    renderIt()
    expect(await screen.findByText('warehouse: 3 tries, 1s wait')).toBeInTheDocument()
    expect(screen.getByText(/orders-cdc reconnects after 30s, then 1m, then keeps the last wait/)).toBeInTheDocument()
  })

  // Nothing is parked, so the dead letter settings do nothing.
  it('turns off what only applies to parked messages', async () => {
    renderIt()
    await userEvent.click(await screen.findByRole('radio', { name: /Leave it on the source/ }))
    expect(useWorkflowStore.getState()).toMatchObject({ onFailure: 'leave_on_source', deadLetters: false, prioritizeDLQ: false })
    expect(screen.getByRole('checkbox', { name: /Replay dead letters on startup/ })).toBeDisabled()
  })
})
