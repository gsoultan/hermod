import { render, renderHook, act, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MantineProvider } from '@mantine/core'
import type { ReactNode } from 'react'
import { vi } from 'vitest'
import { http, HttpResponse } from 'msw'
import { server, signInAs } from '../test/setupTests'
import { useSourceForm } from '@/hooks/useSourceForm'
import { ChangeCaptureReadiness } from '@/components/forms/ChangeCaptureReadiness'
import { saveBlockedReason, type PreflightReport } from '@/lib/preflight'

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => () => {},
  Link: (props: any) => <button {...props} />,
}))

function wrapper({ children }: { children: ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return (
    <MantineProvider>
      <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    </MantineProvider>
  )
}

const red: PreflightReport = {
  engine: 'postgres',
  blocking: true,
  checks: [
    { status: 'ok', title: 'wal_level is logical' },
    {
      status: 'err',
      title: 'public.order_events has no primary key',
      detail: 'Adding it to the publication makes PostgreSQL refuse UPDATE and DELETE on it, for every application.',
      fix: 'ALTER TABLE "public"."order_events" REPLICA IDENTITY FULL;',
    },
    { status: 'warn', title: 'public.customers sends partial updates', detail: 'REPLICA IDENTITY DEFAULT and large columns (notes).' },
  ],
}

const pg = { id: 'new', name: 'orders-db', type: 'postgres', vhost: 'default', worker_id: '', active: true, config: { host: 'db', tables: 'public.orders' } }

describe('change capture pre-flight', () => {
  beforeEach(() => signInAs())

  it('runs after a successful Test and keeps the report', async () => {
    let asked: any
    server.use(
      http.post('/api/sources/test', () => HttpResponse.json({ status: 'ok' })),
      http.post('/api/sources/sample', () => HttpResponse.json({})),
      http.post('/api/sources/preflight', async ({ request }) => { asked = await request.json(); return HttpResponse.json(red) }),
    )
    const { result } = renderHook(() => useSourceForm({ initialData: pg as any, isEditing: false }), { wrapper })
    act(() => { result.current.testMutation.mutate(result.current.source) })
    await waitFor(() => expect(result.current.preflight?.blocking).toBe(true))
    expect(asked.type).toBe('postgres')
    expect(asked.config.tables).toBe('public.orders')
  })

  /**
   * A failed Test is when the readiness matters most: wal_level=replica or a
   * missing publication fails the Test, and the pre-flight is what says why
   * and how to fix it. It used to run only after a successful Test, so the
   * panel never appeared for exactly the sources that needed it.
   */
  it('still runs when the Test fails', async () => {
    server.use(
      http.post('/api/sources/test', () => HttpResponse.json({ error: 'Test failed: publication "billing_pub" does not exist' }, { status: 400 })),
      http.post('/api/sources/preflight', () => HttpResponse.json(red)),
    )
    const { result } = renderHook(() => useSourceForm({ initialData: pg as any, isEditing: false }), { wrapper })
    act(() => { result.current.testMutation.mutate(result.current.source) })
    await waitFor(() => expect(result.current.preflight?.blocking).toBe(true))
  })

  // Two Tests in a row: the first pre-flight answering last must not replace
  // the report for the settings now on screen.
  it('keeps the latest report when an earlier one answers late', async () => {
    let n = 0
    const green: PreflightReport = { engine: 'postgres', blocking: false, checks: [{ status: 'ok', title: 'wal_level is logical' }] }
    server.use(
      http.post('/api/sources/test', () => HttpResponse.json({ status: 'ok' })),
      http.post('/api/sources/sample', () => HttpResponse.json({})),
      http.post('/api/sources/preflight', async () => {
        if (++n === 1) { await new Promise((r) => setTimeout(r, 150)); return HttpResponse.json(red) }
        return HttpResponse.json(green)
      }),
    )
    const { result } = renderHook(() => useSourceForm({ initialData: pg as any, isEditing: false }), { wrapper })
    act(() => { result.current.testMutation.mutate(result.current.source) })
    act(() => { result.current.testMutation.mutate(result.current.source) })
    await waitFor(() => expect(result.current.preflight?.blocking).toBe(false))
    await new Promise((r) => setTimeout(r, 250))
    expect(result.current.preflight?.blocking).toBe(false)
  })

  it('is not asked for a source that does not capture changes', async () => {
    let asked = 0
    server.use(
      http.post('/api/sources/test', () => HttpResponse.json({ status: 'ok' })),
      http.post('/api/sources/sample', () => HttpResponse.json({})),
      http.post('/api/sources/preflight', () => { asked++; return HttpResponse.json(red) }),
    )
    const polling = { ...pg, config: { ...pg.config, use_cdc: 'false' } }
    const { result } = renderHook(() => useSourceForm({ initialData: polling as any, isEditing: false }), { wrapper })
    act(() => { result.current.testMutation.mutate(result.current.source) })
    await waitFor(() => expect(result.current.testResult?.status).toBe('ok'))
    await new Promise((r) => setTimeout(r, 50))
    expect(asked).toBe(0)
    expect(result.current.preflight).toBeNull()
  })

  it('lists every check with the command that fixes it', () => {
    render(<MantineProvider><ChangeCaptureReadiness report={red} /></MantineProvider>)
    expect(screen.getByRole('heading', { name: 'Ready for change capture?' })).toBeInTheDocument()
    expect(screen.getByText('public.order_events has no primary key')).toBeInTheDocument()
    expect(screen.getByText(/refuse UPDATE and DELETE/)).toBeInTheDocument()
    expect(screen.getByText('ALTER TABLE "public"."order_events" REPLICA IDENTITY FULL;')).toBeInTheDocument()
    expect(screen.getByText(/A red line blocks saving with change capture on/)).toBeInTheDocument()
  })

  // A red line would break the flow, or another application, the moment it
  // started; polling needs none of it, so turning capture off lifts the block.
  it('blocks saving only while change capture is on', () => {
    expect(saveBlockedReason(pg as any, red)).toMatch(/turn change capture off/)
    expect(saveBlockedReason({ ...pg, config: { use_cdc: 'false' } } as any, red)).toBe('')
    expect(saveBlockedReason(pg as any, { ...red, blocking: false })).toBe('')
    expect(saveBlockedReason(pg as any, null)).toBe('')
  })
})

describe('source wizard with a pre-flight', () => {
  const noop = () => {}
  const props = (over: any = {}) => ({
    source: pg, isEditing: true, embedded: false, availableVHostsList: ['default'], workers: [], sourceTypes: [],
    testMutation: { mutate: noop, isPending: false }, submitMutation: { mutate: vi.fn(), isPending: false },
    testResult: { status: 'ok', message: 'Connection successful!' }, setTestResult: noop, updateConfig: noop,
    handleSourceChange: noop, onCancel: noop, discoveredTables: [], discoveredDatabases: [], isFetchingTables: false,
    isFetchingDBs: false, fetchTables: noop, fetchDatabases: noop, handleFileUpload: noop, uploading: false,
    allSources: [], setShowSetup: noop, preflight: red, ...over,
  })

  it('turns Save off while a red check stands, and says how to get past it', async () => {
    const { SourceWizard } = await import('@/components/forms/SourceWizard')
    const p = props()
    render(<MantineProvider><SourceWizard {...(p as any)} /></MantineProvider>)
    const save = screen.getByRole('button', { name: /Update Source/ })
    expect(save).toBeDisabled()
    expect(screen.getAllByText(/turn change capture off/).length).toBeGreaterThan(0)
  })

  it('leaves Save on when nothing is red', async () => {
    const { SourceWizard } = await import('@/components/forms/SourceWizard')
    render(<MantineProvider><SourceWizard {...(props({ preflight: { ...red, blocking: false } }) as any)} /></MantineProvider>)
    expect(screen.getByRole('button', { name: /Update Source/ })).toBeEnabled()
  })
})
