import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import { ApprovalsPage } from '@/pages/workflows/ApprovalsPage'

const approvals = [
  { id: 'ap-1aaaaaaa', workflow_id: 'wf1', node_id: 'check', message_id: 'm1', status: 'pending', created_at: '2026-10-29T08:00:00Z' },
  { id: 'ap-2bbbbbbb', workflow_id: 'wf2', node_id: 'form', message_id: 'm2', status: 'pending', created_at: '2026-10-29T08:10:00Z', form_definition: { fields: [{ name: 'reason', type: 'text', label: 'Reason', required: true }] } },
  { id: 'ap-3ccccccc', workflow_id: 'wf1', node_id: 'check', message_id: 'm3', status: 'approved', created_at: '2026-10-28T08:00:00Z', processed_by: 'gembit' },
]
let requested: string[] = []
let decided: { id: string; verb: string; body: any }[] = []

function renderPage() {
  return render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <ApprovalsPage />
      </QueryClientProvider>
    </MantineProvider>,
  )
}

beforeEach(() => {
  requested = []
  decided = []
  signInAs('Editor')
  server.use(
    http.get('/api/approvals', ({ request }) => {
      const q = new URL(request.url).searchParams
      requested.push(q.toString())
      const status = q.get('status')
      const data = status ? approvals.filter((a) => a.status === status) : approvals
      return HttpResponse.json({ data, total: data.length })
    }),
    http.get('/api/workflows', () => HttpResponse.json({ data: [{ id: 'wf1', name: 'Billing sync' }, { id: 'wf2', name: 'Inventory alerts' }], total: 2 })),
    http.post('/api/approvals/:id/:verb', async ({ params, request }) => {
      decided.push({ id: String(params.id), verb: String(params.verb), body: await request.json() })
      return HttpResponse.json({})
    }),
  )
})

const table = async () => screen.findByRole('table', { name: 'Held messages' })
const bodyRows = (t: HTMLElement) => within(t).getAllByRole('row').slice(1)

describe('approvals', () => {
  // The design's table: message, flow, step, how long it has waited, and
  // Reject / Approve on the row.
  it('is a table of what is waiting: message, flow, step, waiting, Reject and Approve', async () => {
    renderPage()
    const t = await table()
    await within(t).findByText('Billing sync')
    expect(within(t).getAllByRole('columnheader').map((h) => h.textContent)).toEqual(
      expect.arrayContaining(['Message', 'Flow', 'Step', 'Waiting']),
    )
    const rows = bodyRows(t)
    expect(rows).toHaveLength(2)
    expect(within(rows[0]).getByText('m1')).toBeInTheDocument()
    expect(within(rows[0]).getByText('check')).toBeInTheDocument()
    expect(requested[0]).toContain('status=pending')
    await userEvent.click(within(rows[0]).getByRole('button', { name: 'Approve' }))
    await vi.waitFor(() => expect(decided).toEqual([{ id: 'ap-1aaaaaaa', verb: 'approve', body: { notes: '', form_data: {} } }]))
  })

  it('sends an approval that needs answers to its review instead of approving blind', async () => {
    renderPage()
    const t = await table()
    const row = (await within(t).findByText('Inventory alerts')).closest('tr')!
    expect(within(row).queryByRole('button', { name: 'Approve' })).not.toBeInTheDocument()
    await userEvent.click(within(row).getByRole('button', { name: 'Review' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByLabelText(/Reason/)).toBeInTheDocument()
  })

  // A brief is what the flow wrote for the person deciding, so they are taken
  // to it instead of approving from the row without seeing it.
  it('opens one with a summary for review and shows the summary', async () => {
    server.use(http.get('/api/approvals', () => HttpResponse.json({
      data: [{ ...approvals[0], form_definition: { brief: '- Drops a table\n- Cannot be undone' } }], total: 1,
    })))
    renderPage()
    const row = bodyRows(await table())[0]
    expect(within(row).getByRole('checkbox')).toBeDisabled()
    expect(within(row).queryByRole('button', { name: 'Approve' })).not.toBeInTheDocument()
    await userEvent.click(within(row).getByRole('button', { name: 'Review' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText('Summary')).toBeInTheDocument()
    expect(within(dialog).getByText(/Cannot be undone/)).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Approve' }))
    await vi.waitFor(() => expect(decided.map((d) => d.verb)).toEqual(['approve']))
  })

  // Ticking several and approving them at once; one that needs answers
  // cannot be ticked, since it has to be reviewed.
  it('approves the ticked ones together, never one that needs answers', async () => {
    renderPage()
    const t = await table()
    await within(t).findByText('Billing sync')
    expect(within(t).getByRole('checkbox', { name: 'Select m2' })).toBeDisabled()
    await userEvent.click(within(t).getByRole('checkbox', { name: 'Select every message shown' }))
    await userEvent.click(screen.getByRole('button', { name: 'Approve 1' }))
    await vi.waitFor(() => expect(decided.map((d) => d.id)).toEqual(['ap-1aaaaaaa']))
  })

  it('shows decided ones with who decided, under All', async () => {
    renderPage()
    await within(await table()).findByText('Billing sync')
    await userEvent.click(screen.getByText('All'))
    await vi.waitFor(() => expect(requested.at(-1)).not.toContain('status='))
    await vi.waitFor(async () => expect(bodyRows(await table())).toHaveLength(3))
    expect(within(await table()).getByText('Approved by gembit')).toBeInTheDocument()
  })

  it('says so when nothing is waiting', async () => {
    server.use(http.get('/api/approvals', () => HttpResponse.json({ data: [], total: 0 })))
    renderPage()
    expect(await screen.findByText('Nothing is waiting for approval')).toBeInTheDocument()
  })
})
