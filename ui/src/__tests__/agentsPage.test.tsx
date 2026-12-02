import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import { ConfirmProvider } from '@/components/common/ConfirmProvider'
import { AgentsPage } from '@/pages/agents/AgentsPage'
import { AddAgentModal } from '@/pages/agents/AddAgentModal'

/**
 * The Agents tab of Connections. hermod-agent had a REST API and nothing in
 * the app: adding one, seeing whether it is connected and claiming its
 * devices all meant curl. The list shows each agent of the vhost, whether it
 * is connected, and the machine it runs on.
 */

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to, params, search: _s, ...rest }: any) => {
    const href = params ? Object.entries(params).reduce((p, [k, v]) => p.replace(`$${k}`, String(v)), to) : to
    return <a href={href} {...rest}>{children}</a>
  },
  useNavigate: () => () => {},
}))
let vhost = 'plant'
vi.mock('@/context/VHostContext', () => ({ useVHost: () => ({ selectedVHost: vhost, availableVHosts: ['plant', 'lab'] }) }))

const spool = { waiting: 0, bytes: 0, dropped: 0, oversize_dropped: 0 }
const pi = {
  agent: {
    id: 'ag1', vhost: 'plant', name: 'Line 1 Pi',
    devices: [{ device_id: 'usb:1', kind: 'serial', enabled: true, serial: { baud_rate: 9600 }, framing: { kind: 'line' } }],
    status: { hostname: 'pi-line1', os: 'linux', arch: 'arm64', version: '0.3.1', last_seen_at: '2026-12-01T10:00:00Z', spool: { ...spool, waiting: 12 } },
  },
  live: { connected: true, unrouted: 0, workflows: 1, acked: 0 },
}
const fresh = {
  agent: { id: 'ag2', vhost: 'plant', name: 'Scale PC', devices: null, status: { spool } },
  live: { connected: false, unrouted: 0, workflows: 0, acked: 0 },
}

let deleted: string[] = []
let created: Array<{ vhost: string; body: unknown }> = []

function api(list: Record<string, unknown[]>) {
  server.use(
    http.get('/api/vhosts/:vhost/agents', ({ params }) => HttpResponse.json(list[params.vhost as string] ?? [])),
    http.delete('/api/agents/:id', ({ params }) => { deleted.push(params.id as string); return new HttpResponse(null, { status: 204 }) }),
    http.post('/api/vhosts/:vhost/agents', async ({ params, request }) => {
      created.push({ vhost: params.vhost as string, body: await request.json() })
      return HttpResponse.json({ ...fresh, token: 'hag_secret_token' }, { status: 201 })
    }),
  )
}

const wrap = (ui: React.ReactNode) => render(
  <MantineProvider>
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
      <ConfirmProvider>{ui}</ConfirmProvider>
    </QueryClientProvider>
  </MantineProvider>,
)

beforeEach(() => { deleted = []; created = []; vhost = 'plant'; signInAs('Editor') })

describe('Agents list', () => {
  it('shows each agent with its state, its machine and how many devices it reads', async () => {
    api({ plant: [pi, fresh] })
    wrap(<AgentsPage />)

    const list = await screen.findByRole('list', { name: 'Agents' })
    const first = within(list).getByText('Line 1 Pi').closest('li')!
    expect(within(first).getByText('Connected')).toBeInTheDocument()
    expect(within(first).getByText(/pi-line1 · linux\/arm64 · v0\.3\.1/)).toBeInTheDocument()
    expect(within(first).getByText(/1 device/)).toBeInTheDocument()
    expect(within(first).getByRole('link', { name: /Line 1 Pi/ })).toHaveAttribute('href', '/agents/ag1')

    const second = within(list).getByText('Scale PC').closest('li')!
    expect(within(second).getByText('Not connected yet')).toBeInTheDocument()
  })

  it('asks for a vhost when every vhost is shown, since an agent belongs to one', async () => {
    vhost = 'all'
    api({ lab: [{ ...fresh, agent: { ...fresh.agent, vhost: 'lab', name: 'Lab bench' } }] })
    const user = userEvent.setup()
    wrap(<AgentsPage />)

    expect(await screen.findByText(/choose a virtual host/i)).toBeInTheDocument()
    await user.click(screen.getByRole('combobox', { name: /virtual host/i }))
    await user.click(await screen.findByRole('option', { name: 'lab', hidden: true }))
    expect(await screen.findByText('Lab bench')).toBeInTheDocument()
  })

  it('says what an agent is for when the vhost has none', async () => {
    api({})
    wrap(<AgentsPage />)
    expect(await screen.findByText('No agents yet')).toBeInTheDocument()
    expect(screen.getByText(/runs on a machine next to your devices/i)).toBeInTheDocument()
  })

  it('deletes an agent after saying what stops', async () => {
    api({ plant: [pi] })
    const user = userEvent.setup()
    wrap(<AgentsPage />)

    await user.click(await screen.findByRole('button', { name: 'More for Line 1 Pi' }))
    await user.click(await screen.findByRole('menuitem', { name: 'Delete' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText(/disconnected/i)).toBeInTheDocument()
    await user.click(within(dialog).getByRole('button', { name: 'Delete agent' }))
    await waitFor(() => expect(deleted).toEqual(['ag1']))
  })
})

describe('Adding an agent', () => {
  it('shows the token once, with the command that installs the agent', async () => {
    api({})
    const user = userEvent.setup()
    const onClose = vi.fn()
    wrap(<AddAgentModal opened onClose={onClose} />)

    const dialog = await screen.findByRole('dialog', { name: 'Add agent' })
    await user.type(within(dialog).getByLabelText(/^name/i), 'Scale PC')
    await user.click(within(dialog).getByRole('button', { name: 'Add agent' }))

    await waitFor(() => expect(created).toEqual([{ vhost: 'plant', body: { name: 'Scale PC' } }]))
    expect(await within(dialog).findByText(/shown only this once/i)).toBeInTheDocument()
    expect(within(dialog).getByText('hag_secret_token')).toBeInTheDocument()
    expect(within(dialog).getByText(/hermod-agent -service install/)).toBeInTheDocument()
    expect(within(dialog).getByRole('link', { name: /open Scale PC/i })).toHaveAttribute('href', '/agents/ag2')
  })

  it('needs a name before it asks the server', async () => {
    api({})
    const user = userEvent.setup()
    wrap(<AddAgentModal opened onClose={() => {}} />)

    const dialog = await screen.findByRole('dialog', { name: 'Add agent' })
    await user.click(within(dialog).getByRole('button', { name: 'Add agent' }))
    expect(await within(dialog).findByText(/give the agent a name/i)).toBeInTheDocument()
    expect(created).toEqual([])
  })
})
