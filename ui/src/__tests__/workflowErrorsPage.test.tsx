import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { server, signInAs } from '../test/setupTests'
import { VHostProvider } from '@/context/VHostContext'
import type { WorkflowError } from '@/lib/workflowErrors'

// The page links with the router's Link; an anchor stands in so the target
// can be read without a RouterProvider.
vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, params, search, children, ...rest }: { to: string; params?: Record<string, string>; search?: Record<string, string>; children: ReactNode }) => {
    let href = to
    for (const [k, v] of Object.entries(params ?? {})) href = href.replace(`$${k}`, v)
    const q = new URLSearchParams(search ?? {}).toString()
    return <a href={q ? `${href}?${q}` : href} {...rest}>{children}</a>
  },
}))

const { WorkflowErrorsPage } = await import('@/pages/monitoring/WorkflowErrorsPage')

/**
 * Activity › Errors: every problem across every flow, in one place. Asked
 * Dec 2026: "do we need to see the error going through the workflows one by
 * one?" This page is the answer that says no.
 */

const minutesAgo = (m: number) => new Date(Date.now() - m * 60_000).toISOString()

const sap: WorkflowError = {
  id: 'e-sap', vhost: 'default', workflow_id: 'wf-inv', sink_id: 'snk-sap', kind: 'messages', cause_key: 'text:x',
  headline: 'SAP refused the connection', error: 'dial tcp 10.0.0.4:443: connection refused',
  count: 214, first_failed_at: minutesAgo(90), last_failed_at: minutesAgo(1), last_message_id: 'inv-9',
  dead_lettered: true, traced: true, workflow_name: 'Invoices to SAP', step_name: 'Write to SAP',
  workflow_active: true, workflow_status: 'running',
}
const slow: WorkflowError = {
  id: 'e-slow', vhost: 'default', workflow_id: 'wf-orders', node_id: 'lookup', kind: 'messages', cause_key: 'diagnosis:slow_query',
  headline: 'The customer lookup took longer than its 5 s limit', error: 'context deadline exceeded',
  diagnosis: { kind: 'slow_query', headline: 'The customer lookup took longer than its 5 s limit', steps: [{ kind: 'create_index', title: 'Add an index on customers(email)', best: true }] },
  count: 3, first_failed_at: minutesAgo(200), last_failed_at: minutesAgo(120),
  dead_lettered: false, traced: false, workflow_name: 'Orders sync', step_name: 'Look up customer',
  workflow_active: true, workflow_status: 'running',
}
const stopped: WorkflowError = {
  id: 'e-stop', vhost: 'default', workflow_id: 'wf-crm', kind: 'stopped', cause_key: 'text:auth',
  headline: 'The source refused the password', error: 'password authentication failed for user "crm"',
  count: 1, first_failed_at: minutesAgo(30), last_failed_at: minutesAgo(30),
  dead_lettered: false, traced: false, workflow_name: 'CRM contacts', step_name: '',
  workflow_active: true, workflow_status: 'error',
}

function errorsApi(rows: WorkflowError[] = [sap, slow, stopped]) {
  const calls: string[] = []
  server.use(
    http.get('/api/workflow-errors', ({ request }) => {
      calls.push('list?' + new URL(request.url).searchParams.toString())
      return HttpResponse.json({ data: rows, open: rows.length })
    }),
    http.post('/api/workflow-errors/:id/fix', ({ params }) => {
      calls.push(`fix ${params.id}`)
      return HttpResponse.json({ id: params.id })
    }),
  )
  return calls
}

function renderPage(role = 'Editor') {
  signInAs(role)
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <MantineProvider>
      <QueryClientProvider client={qc}>
        <VHostProvider>
          <WorkflowErrorsPage />
        </VHostProvider>
      </QueryClientProvider>
    </MantineProvider>,
  )
}

afterEach(() => window.history.replaceState(null, '', '/'))

describe('Errors page', () => {
  it('sums up what is failing, then lists what needs fixing first', async () => {
    errorsApi()
    renderPage()

    const tiles = await screen.findByRole('region', { name: 'Errors summary' })
    expect(await within(tiles).findByText('Flows failing now')).toBeInTheDocument()
    expect(within(tiles).getByTestId('tile-failing')).toHaveTextContent('1')
    expect(within(tiles).getByTestId('tile-stopped')).toHaveTextContent('1')

    const list = screen.getByRole('list', { name: 'Errors' })
    const titles = within(list).getAllByTestId('error-headline').map((n) => n.textContent)
    // The quiet one waits under "All"; failing comes before stopped.
    expect(titles).toEqual(['SAP refused the connection', 'The source refused the password'])
    expect(within(list).getByText('Invoices to SAP › Write to SAP')).toBeInTheDocument()
    expect(within(list).getByText('Still failing')).toBeInTheDocument()
    expect(within(list).getByText('Stopped')).toBeInTheDocument()
  })

  it('shows the quiet problems too under All, and searches by flow', async () => {
    errorsApi()
    renderPage()
    await screen.findByText('SAP refused the connection')

    await userEvent.click(screen.getByRole('radio', { name: 'All in the last 7 days' }))
    expect(await screen.findByText('The customer lookup took longer than its 5 s limit')).toBeInTheDocument()

    await userEvent.type(screen.getByRole('searchbox'), 'orders')
    await waitFor(() => expect(screen.queryByText('SAP refused the connection')).not.toBeInTheDocument())
    expect(screen.getByText('The customer lookup took longer than its 5 s limit')).toBeInTheDocument()
  })

  it('opens a problem in place with the error and where to go next', async () => {
    errorsApi()
    renderPage()
    await userEvent.click(await screen.findByRole('button', { name: /SAP refused the connection/ }))

    const panel = await screen.findByRole('region', { name: 'SAP refused the connection' })
    expect(within(panel).getByText('dial tcp 10.0.0.4:443: connection refused')).toBeInTheDocument()
    expect(within(panel).getByRole('link', { name: 'Open the flow' })).toHaveAttribute('href', '/workflows/wf-inv')
    expect(within(panel).getByRole('link', { name: 'See a failed run' })).toHaveAttribute('href', '/workflows/wf-inv?tab=runs&run=inv-9')
    expect(within(panel).getByRole('link', { name: 'Retry messages in Dead letters' }))
      .toHaveAttribute('href', '/activity?tab=dead-letters&workflow_id=wf-inv')
  })

  it('shows the diagnosis when Hermod has one', async () => {
    window.history.replaceState(null, '', '/activity?tab=errors&error=e-slow')
    errorsApi()
    renderPage()

    // A link to one problem opens it, even when it is quiet.
    const panel = await screen.findByRole('region', { name: 'The customer lookup took longer than its 5 s limit' })
    expect(within(panel).getByText('Add an index on customers(email)')).toBeInTheDocument()
    expect(within(panel).queryByRole('link', { name: 'See a failed run' })).not.toBeInTheDocument()
    expect(within(panel).queryByRole('link', { name: 'Retry messages in Dead letters' })).not.toBeInTheDocument()
  })

  it('lets an editor mark a problem fixed, and not a viewer', async () => {
    const calls = errorsApi()
    renderPage()
    await userEvent.click(await screen.findByRole('button', { name: /SAP refused the connection/ }))
    await userEvent.click(await screen.findByRole('button', { name: 'Mark as fixed' }))
    await waitFor(() => expect(calls).toContain('fix e-sap'))
  })

  it('offers a viewer no Mark as fixed', async () => {
    errorsApi()
    renderPage('Viewer')
    await userEvent.click(await screen.findByRole('button', { name: /SAP refused the connection/ }))
    await screen.findByRole('region', { name: 'SAP refused the connection' })
    expect(screen.queryByRole('button', { name: 'Mark as fixed' })).not.toBeInTheDocument()
  })

  it('says so when nothing fails', async () => {
    errorsApi([])
    renderPage()
    expect(await screen.findByText('Nothing is failing')).toBeInTheDocument()
  })
})
