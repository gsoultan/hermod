import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { server } from '../test/setupTests'
import { ChangesMissingCard } from '@/components/flows/ChangesMissingCard'

const gap = {
  source_id: 'src-1', engine: 'sqlserver', table: 'dbo.orders',
  last_read: '0000002A000001F00003', oldest_kept: '0000003B000000100001',
  last_read_at: '2026-11-27T18:02:00Z', oldest_kept_at: '2026-11-30T07:40:00Z',
  cause: "SQL Server's CDC cleanup job deleted them before Hermod read them",
}

function renderIt(canEdit = true) {
  return render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
        <ChangesMissingCard workflowId="wf-1" canEdit={canEdit} />
      </QueryClientProvider>
    </MantineProvider>,
  )
}

describe('ChangesMissingCard', () => {
  it('shows nothing when no changes are missing', async () => {
    let asked = 0
    server.use(http.get('/api/workflows/wf-1/changes-missing', () => { asked++; return new HttpResponse(null, { status: 204 }) }))
    renderIt()
    await vi.waitFor(() => expect(asked).toBe(1))
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.queryByText(/are missing/)).toBeNull()
  })

  it('says what is missing, why, and how to stop it happening again', async () => {
    server.use(http.get('/api/workflows/wf-1/changes-missing', () => HttpResponse.json(gap)))
    renderIt()
    expect(await screen.findByRole('heading', { name: /Changes to dbo\.orders are missing/ })).toBeInTheDocument()
    expect(screen.getByText(/cleanup job deleted them/)).toBeInTheDocument()
    expect(screen.getByText(/sp_cdc_change_job/)).toBeInTheDocument()
  })

  it('re-reads the table when asked', async () => {
    let body: unknown
    server.use(
      http.get('/api/workflows/wf-1/changes-missing', () => HttpResponse.json(gap)),
      http.post('/api/workflows/wf-1/changes-missing/resolve', async ({ request }) => { body = await request.json(); return new HttpResponse(null, { status: 204 }) }),
    )
    renderIt()
    await userEvent.click(await screen.findByRole('button', { name: 'Re-read and continue' }))
    await vi.waitFor(() => expect(body).toEqual({ choice: 'reread' }))
  })

  // Continuing loses the changes for good, so it takes a second press.
  it('asks once more before continuing with the gap', async () => {
    let body: unknown
    server.use(
      http.get('/api/workflows/wf-1/changes-missing', () => HttpResponse.json(gap)),
      http.post('/api/workflows/wf-1/changes-missing/resolve', async ({ request }) => { body = await request.json(); return new HttpResponse(null, { status: 204 }) }),
    )
    renderIt()
    await userEvent.click(await screen.findByRole('button', { name: 'Continue with the gap' }))
    expect(body).toBeUndefined()
    await userEvent.click(screen.getByRole('button', { name: 'Yes, continue without them' }))
    await vi.waitFor(() => expect(body).toEqual({ choice: 'continue' }))
  })

  it('gives a viewer no buttons', async () => {
    server.use(http.get('/api/workflows/wf-1/changes-missing', () => HttpResponse.json(gap)))
    renderIt(false)
    await screen.findByRole('heading', { name: /are missing/ })
    expect(screen.queryByRole('button', { name: /Re-read/ })).toBeNull()
    expect(screen.getByText(/An Editor can choose/)).toBeInTheDocument()
  })
})
