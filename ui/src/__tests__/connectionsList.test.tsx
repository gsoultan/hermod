import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import { ConnectionsList } from '@/components/connections/ConnectionsList'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to, params, search: _s, ...rest }: any) => {
    const href = params ? Object.entries(params).reduce((p, [k, v]) => p.replace(`$${k}`, String(v)), to) : to
    return <a href={href} {...rest}>{children}</a>
  },
  useNavigate: () => () => {},
}))
vi.mock('@/hooks/useLiveStatuses', () => ({
  useLiveStatuses: () => ({ statuses: { wf1: { source_id: 's2', source_status: 'error' } }, connected: true }),
}))
vi.mock('@/context/VHostContext', () => ({ useVHost: () => ({ selectedVHost: 'all' }) }))

const sources = [
  { id: 's1', name: 'orders-db', type: 'postgresql', vhost: 'prod', active: true, status: 'running', worker_id: 'w1', workspace_id: 'ws1',
    config: { connection_string: 'postgres://app:s3cret@10.0.4.21:5432/orders' } },
  { id: 's2', name: 'clicks', type: 'kafka', vhost: 'prod', active: true },
]
let deleted: string[] = []

function renderList(kind: 'source' | 'sink' = 'source') {
  return render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
        <ConnectionsList kind={kind} />
      </QueryClientProvider>
    </MantineProvider>,
  )
}

beforeEach(() => {
  deleted = []
  signInAs('Editor')
  server.use(
    http.get('/api/sources', () => HttpResponse.json({ data: sources, total: 2 })),
    http.get('/api/sinks', () => HttpResponse.json({ data: [], total: 0 })),
    http.get('/api/workers', () => HttpResponse.json({ data: [{ id: 'w1', name: 'worker-eu' }], total: 1 })),
    http.get('/api/workspaces', () => HttpResponse.json([{ id: 'ws1', name: 'Sales ops' }])),
    http.get('/api/workflows', () => HttpResponse.json({ data: [{ id: 'wf1', name: 'Orders to warehouse', active: true, nodes: [{ id: 'n1', type: 'source', ref_id: 's1' }] }], total: 1 })),
    http.get('/api/cdc-watch', () => HttpResponse.json([])),
    http.delete('/api/sources/:id', ({ params }) => { deleted.push(String(params.id)); return HttpResponse.json({}) }),
  )
})

describe('the connections list', () => {
  // The design's table: name with its type's mark, type, address, used by,
  // status, ⋯; the row opens its settings.
  it('is a table of connections: name, type, address, used by, status, ⋯', async () => {
    renderList()
    await screen.findByText('orders-db')
    const table = screen.getByRole('table', { name: 'Sources' })
    expect(within(table).getAllByRole('columnheader').map((h) => h.textContent)).toEqual(
      expect.arrayContaining(['Name', 'Type', 'Address', 'Used by', 'Status']),
    )
    const rows = within(table).getAllByRole('row').slice(1)
    expect(rows).toHaveLength(2)
    const first = within(rows[0])
    expect(first.getByText('PG')).toBeInTheDocument()
    expect(first.getByText('PostgreSQL')).toBeInTheDocument()
    expect(first.getByText('10.0.4.21:5432')).toBeInTheDocument()
    expect(rows[0]).not.toHaveTextContent('s3cret')
    expect(first.getByText('prod · worker-eu · Sales ops')).toBeInTheDocument()
    expect(first.getByText('Online')).toBeInTheDocument()
    expect(first.getByText('1 flow')).toBeInTheDocument()
    expect(within(rows[1]).getByText('Kafka')).toBeInTheDocument()
    expect(within(rows[1]).getByText('Offline')).toBeInTheDocument()
    expect(within(rows[1]).getByText('Not used')).toBeInTheDocument()
    expect(first.getByRole('link', { name: 'orders-db' })).toHaveAttribute('href', '/sources/s1/edit')
    expect(screen.getByRole('searchbox', { name: 'Search sources' })).toBeInTheDocument()
    expect(screen.getAllByLabelText('Filter by workspace').length).toBeGreaterThan(0)
  })

  // The badge is what sends someone from Connections to the Diagnosis tab
  // before the database's disk fills.
  it('badges a source whose database holds change log nobody reads', async () => {
    server.use(http.get('/api/cdc-watch', () => HttpResponse.json([{
      key: 'k', engine: 'postgres', checked_at: '2026-12-01T08:12:00Z',
      sources: [{ id: 's1', name: 'orders-db', type: 'postgres', vhost: 'prod' }],
      report: { engine: 'postgres', unread: 2, behind: 0, held_bytes: 1, checked_at: '2026-12-01T08:12:00Z', holders: ['a', 'b'].map((name) => ({
        kind: 'logical_slot', name, state: 'unread', status: 'err', alert: true, hermod: false, orphan: false,
        held_bytes: 1, limit_bytes: 0, unread_seconds: 0, reason: '',
      })) },
    }])))
    renderList()
    await screen.findByText('orders-db')
    const rows = within(screen.getByRole('table', { name: 'Sources' })).getAllByRole('row').slice(1)
    expect(await within(rows[0]).findByText('2 change logs nobody reads')).toBeInTheDocument()
    expect(within(rows[1]).queryByText(/change log/)).toBeNull()
  })

  it('asks before deleting and names the running flows that use it', async () => {
    renderList()
    await screen.findByText('orders-db')
    await userEvent.click(screen.getByRole('button', { name: 'More for orders-db' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Delete', hidden: true }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText('Orders to warehouse')).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Delete source' }))
    expect(deleted).toEqual(['s1'])
  })

  it('gives a Viewer no ⋯', async () => {
    signInAs('Viewer')
    renderList()
    await screen.findByText('orders-db')
    expect(screen.queryByRole('button', { name: /More for/ })).not.toBeInTheDocument()
  })

  it('says so when there is nothing, with one button', async () => {
    renderList('sink')
    expect(await screen.findByText('No sinks yet')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Add sink' })).toHaveAttribute('href', '/sinks/new')
  })

  // A connection a flow in another vhost still uses used to read "Not used"
  // here, and its delete warned about nothing.
  it('counts flows in every vhost and warns before deleting from under them', async () => {
    server.use(http.get('/api/connections/usage', () => HttpResponse.json({
      sources: { s1: { total: 3, other_vhosts: 2 }, s2: { total: 0, other_vhosts: 0 } }, sinks: {},
      foreign: [{ kind: 'source', id: 'x9', name: 'Academic Postgres', type: 'postgres', vhost: 'Academic', used_here: 1 }],
    })))
    renderList()
    await screen.findByText('orders-db')
    const rows = within(screen.getByRole('table', { name: 'Sources' })).getAllByRole('row').slice(1)
    expect(await within(rows[0]).findByText('3 flows · 2 in other vhosts')).toBeInTheDocument()

    const shared = await screen.findByRole('table', { name: 'Sources from other vhosts' })
    expect(within(shared).getByText('Academic Postgres')).toBeInTheDocument()
    expect(within(shared).getByText('From Academic')).toBeInTheDocument()
    expect(within(shared).getByText('1 flow here')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'More for orders-db' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Delete', hidden: true }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText(/2 flows in other vhosts also use it/)).toBeInTheDocument()
  })
})
