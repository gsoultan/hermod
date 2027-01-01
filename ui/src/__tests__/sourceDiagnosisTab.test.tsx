import { render, screen } from '@testing-library/react'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { server } from '../test/setupTests'
import { SourceDiagnosisTab, hasDiagnosis } from '@/components/connections/SourceDiagnosisTab'

const empty = (engine: string) => ({
  key: 'k', engine, sources: [{ id: 'src-1', name: 'db', type: 'x', vhost: 'default' }], checked_at: '2026-12-01T08:12:00Z',
  report: { engine, holders: [], unread: 0, behind: 0, held_bytes: 0, checked_at: '2026-12-01T08:12:00Z' },
})

function renderIt(type: string, config: Record<string, string> = {}) {
  return render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <SourceDiagnosisTab sourceId="src-1" source={{ type, config }} canCheck />
      </QueryClientProvider>
    </MantineProvider>,
  )
}

describe('SourceDiagnosisTab', () => {
  it('is offered for every database the change capture watch can check', () => {
    expect(['postgres', 'mssql', 'mysql', 'mariadb'].every((type) => hasDiagnosis({ type }))).toBe(true)
    expect(hasDiagnosis({ type: 'kafka' })).toBe(false)
  })

  it('is offered for a source that polls, to say what it can miss', async () => {
    expect(hasDiagnosis({ type: 'yugabyte' })).toBe(true)
    expect(hasDiagnosis({ type: 'yugabyte', config: { use_cdc: 'false' } })).toBe(false)
    let checks = 0
    server.use(http.post('/api/sources/src-1/cdc-check', () => { checks++; return HttpResponse.json(empty('mysql')) }))
    renderIt('yugabyte', { id_field: 'id' })
    expect(screen.getByText('This source polls for new rows, so it can miss changes')).toBeInTheDocument()
    expect(screen.queryByText('Change capture on this database')).toBeNull()
    expect(checks).toBe(0)
  })

  it('shows how full the Oracle archive area is', async () => {
    const area = {
      kind: 'archive_area', name: 'Recovery area', state: 'filling', status: 'warn', alert: true, hermod: false, orphan: false,
      held_bytes: 90 * 1024 ** 3, limit_bytes: 100 * 1024 ** 3, unread_seconds: -1, reason: 'The recovery area is 90% full.',
    }
    const e = empty('oracle')
    server.use(http.post('/api/sources/src-1/cdc-check', () => HttpResponse.json({ ...e, report: { ...e.report, holders: [area] } })))
    renderIt('oracle', { cdc_method: 'logminer' })
    expect(await screen.findByText('Filling up')).toBeInTheDocument()
    expect(screen.getByText('of 100 GB')).toBeInTheDocument()
    expect(screen.queryByText(/before it is dropped/)).toBeNull()
    expect(screen.queryByText(/Not Hermod/)).toBeNull()
    expect(screen.queryByText('nobody reads')).toBeNull()
  })

  it('does not call an Oracle archive area it may not read fine', async () => {
    const e = empty('oracle')
    server.use(http.post('/api/sources/src-1/cdc-check', () => HttpResponse.json({ ...e, report: { ...e.report, limited: 'Grant the user SELECT on V_$ARCHIVE_DEST.' } })))
    renderIt('oracle', { cdc_method: 'logminer' })
    expect(await screen.findByText(/V_\$ARCHIVE_DEST/)).toBeInTheDocument()
    expect(screen.queryByText(/Nothing on this database keeps/)).toBeNull()
  })

  it('shows SQL Server only the change capture section', async () => {
    let sessions = 0
    server.use(
      http.post('/api/sources/src-1/cdc-check', () => HttpResponse.json(empty('sqlserver'))),
      http.post('/api/sources/src-1/diagnosis', () => { sessions++; return HttpResponse.json({}) }),
    )
    renderIt('mssql')
    expect(await screen.findByText(/Nothing on this database keeps change log/)).toBeInTheDocument()
    expect(screen.queryByText('Connections and queries')).toBeNull()
    expect(sessions).toBe(0)
  })

  it('keeps the connection diagnosis under it for PostgreSQL', async () => {
    server.use(
      http.post('/api/sources/src-1/cdc-check', () => HttpResponse.json(empty('postgres'))),
      http.post('/api/sources/src-1/diagnosis', () => HttpResponse.json({ error: 'nope' }, { status: 502 })),
    )
    renderIt('postgres')
    expect(await screen.findByText('Change capture on this database')).toBeInTheDocument()
    expect(screen.getByText('Connections and queries')).toBeInTheDocument()
    expect(await screen.findByText('Hermod could not diagnose this database')).toBeInTheDocument()
  })
})
