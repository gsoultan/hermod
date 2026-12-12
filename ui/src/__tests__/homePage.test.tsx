import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { Notifications } from '@mantine/notifications'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { VHostProvider } from '@/context/VHostContext'
import { server, signInAs } from '../test/setupTests'
import type { DashboardStats } from '@/hooks/useDashboardStream'
import { HomePage } from '@/pages/home/HomePage'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to, params, search, ...props }: any) => {
    const href = params ? Object.entries(params).reduce((p, [k, v]) => p.replace(`$${k}`, String(v)), to) : to
    const qs = search ? `?${new URLSearchParams(search)}` : ''
    return <a href={`${href}${qs}`} {...props}>{children}</a>
  },
  useNavigate: () => () => {},
}))

const stats: DashboardStats = {
  active_sources: 2, active_sinks: 2, active_workflows: 2, total_processed: 12000, total_lag: 0,
  total_errors: 1, failed_workflows: 1, uptime: 3600, active_workers: 1, total_workflows: 3,
  total_sources: 2, total_sinks: 2, throughput: 1184, error_rate: 0.01, avg_latency_ms: 12,
  backpressure: 0.1, circuit_breakers_open: 0,
  cpu_cores: 4, cpu_usage: 0.2, memory_total_bytes: 0, memory_used_bytes: 0, storage_total_bytes: 0, storage_used_bytes: 0,
} as DashboardStats

let streamStats: DashboardStats = stats

vi.mock('@/hooks/useDashboardStream', async (importOriginal) => {
  const actual = await importOriginal<Record<string, unknown>>()
  return {
    ...actual,
    useDashboardStream: () => ({ stats: streamStats, series: [1100, 1184], connection: 'live', error: null }),
  }
})

const flows = [
  { id: 'wf1', name: 'Orders to warehouse', active: true, status: 'running', vhost: 'prod' },
  { id: 'wf2', name: 'Payments to ledger', active: true, status: 'error', vhost: 'prod' },
  { id: 'wf3', name: 'Nightly export', active: false, status: 'stopped', vhost: 'prod' },
]

let bootstrapped = 0

function renderHome() {
  return render(
    <MantineProvider>
      <Notifications />
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <VHostProvider>
          <HomePage now={new Date('2026-10-29T09:00:00')} />
        </VHostProvider>
      </QueryClientProvider>
    </MantineProvider>,
  )
}

beforeEach(() => {
  bootstrapped = 0
  streamStats = stats
  signInAs('Administrator', 'gembit')
  server.use(
    http.get('/api/vhosts', () => HttpResponse.json({ data: [] })),
    http.get('/api/workflows', () => HttpResponse.json({ data: flows, total: flows.length })),
    http.get('/api/dashboard/history', () => HttpResponse.json([
      { avg_latency_ms: 10, total_lag: 0, total_errors: 0, throughput: 1100 },
      { avg_latency_ms: 12, total_lag: 40, total_errors: 1, throughput: 1184 },
    ])),
    http.get('/api/approvals', () => HttpResponse.json({ data: [{ id: 'a1' }], total: 1 })),
    http.get('/api/dead-letters/stats', () => HttpResponse.json({ queued: 42, last_24h: 42 })),
    http.get('/api/logs', () => HttpResponse.json({ data: [] })),
    http.get('/api/cdc-watch', () => HttpResponse.json([])),
    http.get('/api/workflow-errors', () => HttpResponse.json({ data: [], open: 0 })),
    http.post('/api/infra/bootstrap-scenario', () => { bootstrapped += 1; return HttpResponse.json({ message: 'ok' }) }),
  )
})

describe('Home', () => {
  // A change log nobody reads fills the disk under every flow on that
  // server, so it is a Home row of its own, one per database.
  it('names a database holding change log nobody reads, and opens its diagnosis', async () => {
    server.use(http.get('/api/cdc-watch', () => HttpResponse.json([{
      key: 'postgres|db:5432|orders', engine: 'postgres', checked_at: '2026-10-29T08:55:00Z',
      sources: [{ id: 'src-orders', name: 'orders-db', type: 'postgres', vhost: 'prod' }],
      report: { engine: 'postgres', unread: 1, behind: 0, held_bytes: 38.2 * 1024 ** 3, checked_at: '2026-10-29T08:55:00Z', holders: [{
        kind: 'logical_slot', name: 'debezium_orders', state: 'unread', status: 'err', alert: true, hermod: false, orphan: false,
        held_bytes: 38.2 * 1024 ** 3, limit_bytes: 0, unread_seconds: 777600, reason: 'No program has read this slot for 9 days.',
      }] },
    }])))
    renderHome()
    const needs = await screen.findByRole('list', { name: 'Needs you' })
    const title = await within(needs).findByText('orders-db is holding 38.2 GB of change log nobody reads')
    const row = title.closest('li') as HTMLElement
    expect(within(row).getByText('No program has read this slot for 9 days.')).toBeInTheDocument()
    expect(within(row).getByRole('link', { name: 'Review' })).toHaveAttribute('href', '/sources/src-orders/edit?tab=diagnosis')
  })

  it('greets by name and says how the platform is doing in one line', async () => {
    renderHome()
    expect(await screen.findByRole('heading', { level: 1, name: 'Good morning, gembit' })).toBeInTheDocument()
    expect(screen.getByText('3 flows · 2 running · 1,184 events/s')).toBeInTheDocument()
    // Live is the top bar's now, on every page, not Home's alone.
  })

  it('lists what needs you, each with the one button that deals with it', async () => {
    renderHome()
    const list = await screen.findByRole('list', { name: 'Needs you' })
    expect(within(list).getByText('Payments to ledger stopped')).toBeInTheDocument()
    expect(within(list).getByRole('link', { name: 'Fix it' })).toHaveAttribute('href', '/workflows/wf2')
    expect(within(list).getByText('42 messages are waiting in Dead letters')).toBeInTheDocument()
    expect(within(list).getByRole('link', { name: 'Retry them' })).toHaveAttribute('href', '/activity?tab=dead-letters')
    expect(within(list).getByText('1 message held for your approval')).toBeInTheDocument()
    expect(within(list).getByRole('link', { name: 'Review' })).toHaveAttribute('href', '/approvals?tab=held')
    expect(screen.getByText('3 items')).toBeInTheDocument()
  })

  // The design's strip under the greeting: four figures, each with its trend.
  it('shows throughput, latency, consumer lag and dead letters at a glance', async () => {
    server.use(http.get('/api/workflows', () => HttpResponse.json({ data: [
      ...flows, { id: 'wf4', name: 'Sensors to TimescaleDB', active: true, status: 'running', total_lag: 4100 },
    ], total: 4 })))
    streamStats = { ...stats, total_lag: 4100 }
    renderHome()
    const glance = await screen.findByRole('group', { name: 'At a glance' })
    const stat = (label: string) => within(glance).getByText(label).closest('.hermod-stat') as HTMLElement
    expect(stat('Throughput')).toHaveTextContent('1,184/s')
    expect(stat('Average latency')).toHaveTextContent('12ms')
    expect(stat('Consumer lag')).toHaveTextContent('4,100waiting')
    expect(await within(stat('Consumer lag')).findByText('Sensors to TimescaleDB')).toBeInTheDocument()
    expect(stat('Dead letters, 24 h')).toHaveTextContent('42')
  })

  // Asked Dec 2026: "is it 282188 ms, why not seconds if the number is
  // already that big?" Past a minute the tile reads in minutes.
  it('shows a large average latency in minutes, not hundreds of thousands of ms', async () => {
    streamStats = { ...stats, avg_latency_ms: 282_188 }
    renderHome()
    const glance = await screen.findByRole('group', { name: 'At a glance' })
    const tile = within(glance).getByText('Average latency').closest('.hermod-stat') as HTMLElement
    expect(tile).toHaveTextContent('4.7min')
    expect(tile).not.toHaveTextContent('282,188')
  })

  // Asked Dec 2026: "on home if I see the errors, what is the UI?" One row
  // for every failing flow, and the top three problems under it, each a link
  // straight to that problem on Activity › Errors.
  it('sums up the errors in one row and lists the top three problems', async () => {
    const recent = new Date(Date.now() - 60_000).toISOString()
    const p = (id: string, wf: string, name: string, headline: string) => ({
      id, vhost: 'prod', workflow_id: wf, kind: 'messages', cause_key: id, headline, error: headline, count: 5,
      first_failed_at: recent, last_failed_at: recent, dead_lettered: false, traced: false,
      workflow_name: name, step_name: 'Write', workflow_active: true, workflow_status: 'running',
    })
    server.use(http.get('/api/workflow-errors', () => HttpResponse.json({ data: [
      p('e1', 'wf2', 'Payments to ledger', 'The ledger refused the write'),
      p('e2', 'wf1', 'Orders to warehouse', 'Warehouse timed out'),
      p('e3', 'wf1', 'Orders to warehouse', 'Bad SKU'),
      p('e4', 'wf1', 'Orders to warehouse', 'Fourth problem'),
    ], open: 4 })))
    renderHome()

    const list = await screen.findByRole('list', { name: 'Needs you' })
    expect(await within(list).findByText('2 flows are failing')).toBeInTheDocument()
    expect(within(list).getByRole('link', { name: 'See the errors' })).toHaveAttribute('href', '/activity?tab=errors')
    // Payments to ledger is in Errors, so it has no row of its own any more.
    expect(within(list).queryByText('Payments to ledger stopped')).not.toBeInTheDocument()

    const top = screen.getByRole('list', { name: 'Top problems' })
    const links = within(top).getAllByRole('link')
    expect(links).toHaveLength(3)
    expect(links[0]).toHaveAttribute('href', '/activity?tab=errors&error=e1')
    expect(links[0]).toHaveTextContent('The ledger refused the write')
    expect(links[0]).toHaveTextContent('Payments to ledger › Write')
  })

  it('says so when nothing needs you', async () => {
    streamStats = { ...stats, failed_workflows: 0 }
    server.use(
      http.get('/api/workflows', () => HttpResponse.json({ data: [flows[0]], total: 1 })),
      http.get('/api/approvals', () => HttpResponse.json({ data: [], total: 0 })),
      http.get('/api/dead-letters/stats', () => HttpResponse.json({ queued: 0 })),
    )
    renderHome()
    expect(await screen.findByText('Everything is running normally')).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: 'Needs you' })).not.toBeInTheDocument()
  })

  // Home shows the first flows as the table Flows uses; switching one on or
  // off is on Flows, where the whole list is.
  it('shows the first flows as a table and a way to the full list', async () => {
    renderHome()
    const table = await screen.findByRole('table', { name: 'Flows' })
    expect(await within(table).findByRole('link', { name: 'Orders to warehouse' })).toHaveAttribute('href', '/workflows/wf1')
    expect(within(table).getAllByRole('row')).toHaveLength(4)
    expect(screen.queryByRole('switch')).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'View all 3 flows' })).toHaveAttribute('href', '/workflows')
    expect(screen.getByRole('link', { name: 'New flow' })).toHaveAttribute('href', '/workflows/new')
  })

  it('gives a Viewer no New flow', async () => {
    signInAs('Viewer', 'vee')
    renderHome()
    await screen.findByRole('table', { name: 'Flows' })
    expect(screen.queryByRole('link', { name: 'New flow' })).not.toBeInTheDocument()
  })

  it('keeps the platform metrics under the flows', async () => {
    renderHome()
    expect(await screen.findByText('Platform')).toBeInTheDocument()
    expect(screen.getByText('Circuit Breakers')).toBeInTheDocument()
    // Throughput, latency and lag are not repeated here: the strip has them.
    expect(screen.queryByText('Avg Latency')).not.toBeInTheDocument()
    // Lineage moved up to the page's header, beside New flow.
    expect(screen.getAllByRole('button', { name: /Lineage/ })).toHaveLength(1)
  })

  it('turns into the three-step start when nothing exists yet, with a sample to load', async () => {
    streamStats = { ...stats, total_sources: 0, total_sinks: 0, total_workflows: 0, active_workflows: 0, failed_workflows: 0 }
    server.use(
      http.get('/api/workflows', () => HttpResponse.json({ data: [], total: 0 })),
      http.get('/api/approvals', () => HttpResponse.json({ data: [], total: 0 })),
      http.get('/api/dead-letters/stats', () => HttpResponse.json({ queued: 0 })),
    )
    renderHome()
    const steps = await screen.findByRole('list', { name: 'Get started' })
    expect(within(steps).getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      expect.stringContaining('Connect a source'),
      expect.stringContaining('Connect a sink'),
      expect.stringContaining('Make your first flow'),
    ])
    await userEvent.click(screen.getByRole('button', { name: 'Load a sample' }))
    await waitFor(() => expect(bootstrapped).toBe(1))
    expect(screen.queryByRole('table', { name: 'Flows' })).not.toBeInTheDocument()
  })
})
