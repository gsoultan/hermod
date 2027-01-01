import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { server } from '../test/setupTests'
import { ChangeCapture } from '@/components/connections/ChangeCapture'
import type { CdcEntry } from '@/lib/cdcWatch'

const GB = 1024 ** 3

const entry: CdcEntry = {
  key: 'postgres|db:5432|orders',
  engine: 'postgres',
  sources: [{ id: 'src-1', name: 'orders-db', type: 'postgres', vhost: 'default' }],
  checked_at: '2026-12-01T08:12:00Z',
  report: {
    engine: 'postgres', unread: 1, behind: 0, held_bytes: 38.25 * GB, checked_at: '2026-12-01T08:12:00Z',
    notes: ['wal_level is logical · 2 of 10 slots in use'],
    holders: [
      {
        kind: 'logical_slot', name: 'debezium_orders', state: 'unread', status: 'err', alert: true, hermod: false, orphan: false,
        client: 'debezium', held_bytes: 38.2 * GB, limit_bytes: 50 * GB, unread_seconds: 9 * 86400, left_seconds: -1,
        reason: 'No program has read this slot for 9 days, so PostgreSQL keeps every WAL file written since.',
        fix: "SELECT pg_drop_replication_slot('debezium_orders');",
        caution: 'Dropping it is permanent. Hermod never drops a slot for you.',
        facts: [{ label: 'WAL status', value: 'extended' }],
      },
      {
        kind: 'logical_slot', name: 'hermod_slot', state: 'reading', status: 'ok', alert: false, hermod: true, orphan: false,
        owners: [{ source_id: 'src-1', source_name: 'orders-db', workflow_id: 'wf-1', workflow_name: 'Orders to Warehouse', active: true }],
        held_bytes: 48 * 1024 ** 2, limit_bytes: 50 * GB, unread_seconds: 0, left_seconds: -1, reason: 'Hermod reads this slot and keeps up.',
      },
    ],
  },
}

function renderIt(canCheck = true) {
  return render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <ChangeCapture sourceId="src-1" canCheck={canCheck} />
      </QueryClientProvider>
    </MantineProvider>,
  )
}

describe('ChangeCapture', () => {
  it('lists what holds change log, worst open first, with the command to fix it', async () => {
    let calls = 0
    server.use(http.post('/api/sources/src-1/cdc-check', () => { calls++; return HttpResponse.json(entry) }))
    renderIt()

    expect(await screen.findByText('Change capture on this database')).toBeInTheDocument()
    const summary = await screen.findByLabelText('Summary')
    expect(within(summary).getByText('1')).toBeInTheDocument()
    expect(within(summary).getByText('38.3 GB')).toBeInTheDocument()

    const bad = document.querySelector('[data-holder="debezium_orders"]') as HTMLElement
    expect(bad.dataset.status).toBe('err')
    expect(within(bad).getByText('Nobody reads it')).toBeInTheDocument()
    expect(within(bad).getByText(/Not Hermod · debezium/)).toBeInTheDocument()
    // The worst one is open: why, the fix and its caution are visible.
    expect(within(bad).getByText(/keeps every WAL file written since/)).toBeVisible()
    expect(within(bad).getByText("SELECT pg_drop_replication_slot('debezium_orders');")).toBeInTheDocument()
    expect(within(bad).getByText(/Hermod never drops a slot for you/)).toBeInTheDocument()

    const ours = document.querySelector('[data-holder="hermod_slot"]') as HTMLElement
    expect(within(ours).getByText('Keeping up')).toBeInTheDocument()
    expect(within(ours).getByText(/Hermod · Orders to Warehouse/)).toBeInTheDocument()

    expect(screen.getByText(/2 of 10 slots in use/)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Check again' }))
    await vi.waitFor(() => expect(calls).toBe(2))
  })

  // MongoDB keeps nothing for a reader; what matters there is whether a flow
  // is about to lose its place.
  it('shows a flow about to lose its place, and how to keep the log longer', async () => {
    const mongo: CdcEntry = {
      ...entry, key: 'mongodb|m1:27017|', engine: 'mongodb',
      report: {
        engine: 'mongodb', unread: 0, behind: 1, held_bytes: 2 * GB, checked_at: entry.checked_at,
        holders: [{
          kind: 'flow_place', name: 'shop', state: 'at_risk', status: 'warn', alert: true, hermod: true, orphan: false,
          owners: [{ source_id: 'src-1', source_name: 'shop', workflow_id: 'wf-1', workflow_name: 'Sync orders', active: false }],
          held_bytes: -1, limit_bytes: 0, unread_seconds: -1, left_seconds: 4 * 3600,
          reason: '"Sync orders" is not running.', fix: 'db.adminCommand({ replSetResizeOplog: 1, minRetentionHours: 168 })',
        }],
      },
    }
    server.use(http.post('/api/sources/src-1/cdc-check', () => HttpResponse.json(mongo)))
    renderIt()
    const summary = await screen.findByLabelText('Summary')
    expect(within(summary).getByText('oplog on disk')).toBeInTheDocument()
    expect(within(summary).queryByText('nobody reads')).toBeNull()
    const place = document.querySelector('[data-holder="shop"]') as HTMLElement
    expect(within(place).getByText('About to lose its place')).toBeInTheDocument()
    expect(within(place).getByText(/Where a flow reads on · Hermod · Sync orders/)).toBeInTheDocument()
    expect(within(place).getByText('To keep the change log longer')).toBeInTheDocument()
  })

  it('says so when nothing keeps change log', async () => {
    server.use(http.post('/api/sources/src-1/cdc-check', () => HttpResponse.json({ ...entry, report: { ...entry.report, holders: [], unread: 0, held_bytes: 0 } })))
    renderIt()
    expect(await screen.findByText(/Nothing on this database keeps change log/)).toBeInTheDocument()
  })

  it('says when the database could not be checked', async () => {
    server.use(http.post('/api/sources/src-1/cdc-check', () => HttpResponse.json({ error: 'connection refused' }, { status: 502 })))
    renderIt()
    expect(await screen.findByText('Hermod could not check change capture here')).toBeInTheDocument()
  })

  // A viewer may not make Hermod connect, but may see what the background
  // watch already found.
  it('shows a viewer the background check without connecting', async () => {
    let checks = 0
    server.use(
      http.post('/api/sources/src-1/cdc-check', () => { checks++; return HttpResponse.json(entry) }),
      http.get('/api/cdc-watch', () => HttpResponse.json([entry])),
    )
    renderIt(false)
    expect(await screen.findByText('debezium_orders')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Check again' })).toBeNull()
    expect(checks).toBe(0)
  })
})
