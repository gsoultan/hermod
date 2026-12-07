import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { server } from '../test/setupTests'
import { PausedOnFailureCard } from '@/components/flows/PausedOnFailureCard'
import type { WorkflowHalt } from '@/lib/workflowHalt'

const halt: WorkflowHalt = {
  id: 'h-1', at: '2026-12-07T05:00:00Z', sink_id: 'snk-1', error: 'insert or update on table "orders" violates foreign key constraint',
  attempts: 4, message_id: 'm-42', operation: 'update', schema: 'public', table: 'orders',
  payload: '{"id":42,"customer_id":7}', editable: true, rows: 1,
}

function renderIt(h: WorkflowHalt | null = halt, canOperate = true) {
  return render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
        <PausedOnFailureCard workflowId="wf-1" halt={h} canOperate={canOperate} nameOf={(id) => (id === 'snk-1' ? 'orders-db' : undefined)} />
      </QueryClientProvider>
    </MantineProvider>,
  )
}

function answers() {
  const got: any[] = []
  server.use(http.post('/api/workflows/wf-1/halt/resolve', async ({ request }) => {
    got.push(await request.json())
    return new HttpResponse(null, { status: 202 })
  }))
  return got
}

describe('PausedOnFailureCard', () => {
  it('shows nothing when the flow is not paused', () => {
    renderIt(null)
    expect(screen.queryByTestId('paused-card')).toBeNull()
  })

  it('says what failed, where, and why', () => {
    renderIt()
    expect(screen.getByRole('heading', { name: 'Paused on a failed message' })).toBeInTheDocument()
    expect(screen.getByText(/UPDATE on public\.orders failed writing to orders-db after 4 tries/)).toBeInTheDocument()
    expect(screen.getByText(/violates foreign key constraint/)).toBeInTheDocument()
  })

  it('retries the message', async () => {
    const got = answers()
    renderIt()
    await userEvent.click(screen.getByRole('button', { name: 'Retry now' }))
    await vi.waitFor(() => expect(got).toEqual([{ halt_id: 'h-1', action: 'retry' }]))
  })

  // A skip lets later changes to the same record overtake this one, so it
  // waits for the word to be typed.
  it('skips only once "skip" is typed', async () => {
    const got = answers()
    renderIt()
    await userEvent.click(screen.getByRole('button', { name: 'Skip it' }))
    const confirm = await screen.findByRole('button', { name: 'Skip and park it' })
    expect(confirm).toBeDisabled()
    await userEvent.type(screen.getByLabelText(/Type "skip" to confirm/), 'skip')
    expect(confirm).toBeEnabled()
    await userEvent.click(confirm)
    await vi.waitFor(() => expect(got).toEqual([{ halt_id: 'h-1', action: 'skip' }]))
  })

  it('sends an edited payload with the retry', async () => {
    const got = answers()
    renderIt()
    await userEvent.click(screen.getByRole('button', { name: 'Edit and retry' }))
    const editor = await screen.findByLabelText('Edited payload')
    await userEvent.clear(editor)
    await userEvent.type(editor, '{{"id":42,"customer_id":8}')
    await userEvent.click(screen.getByRole('button', { name: 'Retry with this payload' }))
    await vi.waitFor(() => expect(got).toEqual([{ halt_id: 'h-1', action: 'retry', payload: '{"id":42,"customer_id":8}' }]))
  })

  it('cannot edit a message the engine cannot take a new payload for', () => {
    renderIt({ ...halt, editable: false, rows: 3 })
    expect(screen.getByRole('button', { name: 'Edit and retry' })).toBeDisabled()
  })

  it('leaves the answer to an Operator', () => {
    renderIt(halt, false)
    expect(screen.queryByRole('button', { name: 'Retry now' })).toBeNull()
    expect(screen.getByText(/An Operator can retry the message/)).toBeInTheDocument()
  })
})
