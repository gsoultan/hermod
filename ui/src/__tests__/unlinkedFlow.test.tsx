import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { Notifications } from '@mantine/notifications'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import { ConfirmProvider } from '@/components/common/ConfirmProvider'
import { ReleaseDialog } from '@/pages/environments/ReleaseDialog'
import { ConnectRequests } from '@/pages/environments/ConnectRequests'
import { waitingApprovals } from '@/lib/approvals'

vi.mock('@tanstack/react-router', () => ({
  useParams: () => ({}),
  Link: ({ children, to }: { children: ReactNode; to: string }) => <a href={to}>{children}</a>,
}))

function wrap(ui: ReactNode) {
  return render(
    <MantineProvider>
      <Notifications />
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
        <ConfirmProvider>{ui}</ConfirmProvider>
      </QueryClientProvider>
    </MantineProvider>,
  )
}

const production = {
  id: 'l-1', name: 'Production', url: 'https://prod', role: 'production', created_by: 'root', created_at: '',
  reachable: true, vhost: 'Academic', target_vhost: 'Academic',
}

const asked = { id: 'cr-1', vhost: 'Osiris', workflow_id: 'wf-o', workflow_name: 'Training Analysis Submitted', requested_by: 'ada', requested_at: '2026-12-08T08:10:00Z' }

function unlinked(over: Record<string, unknown> = {}) {
  return {
    groups: [],
    unlinked: [{ workflow_id: 'wf-o', workflow_name: 'Training Analysis Submitted', vhost: 'Osiris', secrets: ['POSTGRE_HOST', 'POSTGRE_PASSWORD'], ...over }],
    ready: false,
  }
}

function common(links: unknown[]) {
  server.use(
    http.get('/api/environments/self', () => HttpResponse.json({ name: 'Staging', role: 'staging' })),
    http.get('/api/environments/ready', () => HttpResponse.json([])),
    http.get('/api/environments/links', () => HttpResponse.json(links)),
    http.get('/api/vhosts', () => HttpResponse.json({ data: [{ name: 'Academic' }, { name: 'Osiris' }] })),
  )
}

const open = () => wrap(<ReleaseDialog opened onClose={() => {}} items={[{ workflow_id: 'wf-o', version: 0 }]} />)

// The warning used to end at "An administrator connects it under Settings ›
// Environments › Setup": an administrator had to go and find the page, and
// anyone else had no way forward at all.
describe('a flow whose vhost promotes nowhere', () => {
  it('lets an administrator connect the vhost from the promote dialog', async () => {
    signInAs('Administrator', 'root')
    common([production])
    let added: unknown = null
    server.use(
      http.post('/api/environments/releases/preview', () => HttpResponse.json(unlinked())),
      http.post('/api/environments/links/l-1/vhosts', async ({ request }) => {
        added = await request.json()
        return HttpResponse.json([{ ...production, id: 'l-2', vhost: 'Osiris', target_vhost: 'Osiris' }], { status: 201 })
      }),
    )
    const user = userEvent.setup()
    open()
    expect(await screen.findByText("Osiris doesn't promote anywhere yet")).toBeInTheDocument()
    await user.click(await screen.findByRole('button', { name: 'Connect Osiris to Production' }))
    const dialog = await screen.findByRole('dialog', { name: 'Add vhosts to Production' })
    expect(await within(dialog).findByRole('checkbox', { name: 'Osiris' })).toBeChecked()
    await user.click(within(dialog).getByRole('button', { name: 'Add 1 vhost' }))
    await waitFor(() => expect(added).toEqual({ routes: [{ vhost: 'Osiris', target_vhost: 'Osiris' }] }))
  })

  it('sends an administrator with no server yet to connect one first', async () => {
    signInAs('Administrator', 'root')
    common([])
    server.use(http.post('/api/environments/releases/preview', () => HttpResponse.json(unlinked())))
    open()
    expect(await screen.findByText(/not connected to any server yet/)).toBeInTheDocument()
    expect(screen.getByText('Connect a server')).toBeInTheDocument()
  })

  it('lets anyone else ask an administrator, and says when they did', async () => {
    signInAs('Editor', 'ada')
    common([production])
    let asks: unknown[] = []
    server.use(
      http.post('/api/environments/releases/preview', () => HttpResponse.json(unlinked(asks.length ? { asked } : {}))),
      http.post('/api/environments/connect-requests', async ({ request }) => {
        asks = [...asks, await request.json()]
        return HttpResponse.json(asked, { status: 201 })
      }),
    )
    const user = userEvent.setup()
    open()
    expect(await screen.findByText(/Only an administrator can connect Osiris to Production/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Connect Osiris/ })).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Ask an administrator' }))
    expect(await screen.findByRole('button', { name: 'Asked' })).toBeDisabled()
    expect(asks).toEqual([{ workflow_id: 'wf-o' }])
    expect(screen.getByText(/ada asked on/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Send for approval' })).toBeDisabled()
  })

  it('lists the secrets the flow reads before the vhost is connected', async () => {
    signInAs('Editor', 'ada')
    common([production])
    server.use(http.post('/api/environments/releases/preview', () => HttpResponse.json(unlinked())))
    open()
    expect(await screen.findByText('2 secrets go with it')).toBeInTheDocument()
    expect(screen.getByText('POSTGRE_HOST, POSTGRE_PASSWORD')).toBeInTheDocument()
    expect(await screen.findByText(/Promote checks which of them Production does not have yet/)).toBeInTheDocument()
  })
})

describe('requests to connect a vhost, for an administrator', () => {
  it('connects the vhost, or dismisses the request', async () => {
    signInAs('Administrator', 'root')
    common([production])
    let dismissed = ''
    server.use(
      http.get('/api/environments/connect-requests', () => HttpResponse.json(dismissed ? [] : [asked])),
      http.delete('/api/environments/connect-requests/:id', ({ params }) => {
        dismissed = String(params.id)
        return new HttpResponse(null, { status: 204 })
      }),
    )
    const user = userEvent.setup()
    wrap(<ConnectRequests />)
    expect(await screen.findByText(/ada asked on .* to connect it, to promote/)).toBeInTheDocument()
    await user.click(await screen.findByRole('button', { name: 'Connect Osiris' }))
    const dialog = await screen.findByRole('dialog', { name: 'Add vhosts to Production' })
    expect(await within(dialog).findByRole('checkbox', { name: 'Osiris' })).toBeChecked()
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await user.click(screen.getByRole('button', { name: 'Dismiss Osiris' }))
    await waitFor(() => expect(dismissed).toBe('cr-1'))
    await waitFor(() => expect(screen.queryByText(/ada asked on/)).not.toBeInTheDocument())
  })

  it('counts them as waiting only for an administrator', () => {
    const none = { held: 0, received: [], sent: [], links: [], vhostRequests: 0, connectRequests: 2 }
    expect(waitingApprovals({ ...none, role: 'Administrator', username: 'root' }).requests).toBe(2)
    expect(waitingApprovals({ ...none, role: 'Editor', username: 'ada' }).total).toBe(0)
  })
})
