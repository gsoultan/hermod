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

function renderIt(type: string) {
  return render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <SourceDiagnosisTab sourceId="src-1" sourceType={type} canCheck />
      </QueryClientProvider>
    </MantineProvider>,
  )
}

describe('SourceDiagnosisTab', () => {
  it('is offered for every database the change capture watch can check', () => {
    expect(['postgres', 'mssql', 'mysql', 'mariadb'].every(hasDiagnosis)).toBe(true)
    expect(hasDiagnosis('kafka')).toBe(false)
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
