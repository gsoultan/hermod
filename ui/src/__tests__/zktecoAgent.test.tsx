import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import { ConfirmProvider } from '@/components/common/ConfirmProvider'
import { AgentDetailPage } from '@/pages/agents/AgentDetailPage'
import { ClockPage } from '@/pages/agents/ClockPage'

/**
 * ZKTeco attendance clocks on an agent: claimed from the LAN scan with their
 * Comm key and time zone, shown with what the clock last reported, and opened
 * on a page with their latest punches as the JSON a flow receives. No
 * biometric data is read, and the form says so.
 */

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to, params, search: _s, ...rest }: any) => {
    const href = params ? Object.entries(params).reduce((p, [k, v]) => p.replace(`$${k}`, String(v)), to) : to
    return <a href={href} {...rest}>{children}</a>
  },
  useNavigate: () => () => {},
  useParams: () => ({ agentId: 'ag1', deviceId: 'zkteco:192.168.10.21:4370' }),
}))

const browserZone = Intl.DateTimeFormat().resolvedOptions().timeZone
const spool = { waiting: 0, bytes: 0, dropped: 0, oversize_dropped: 0 }
const front = {
  device_id: 'zkteco:192.168.10.21:4370', kind: 'zkteco', name: 'Front door clock', enabled: true, framing: { kind: '' },
  zkteco: { address: '192.168.10.21', comm_key_set: true, time_zone: 'Asia/Jakarta', live: true, check_interval_s: 60 },
}
const canteen = {
  device_id: 'zkteco:192.168.10.23:4370', kind: 'zkteco', name: 'Canteen', enabled: true, framing: { kind: '' },
  zkteco: { address: '192.168.10.23', live: false, check_interval_s: 300 },
}

function agent() {
  return {
    agent: {
      id: 'ag1', vhost: 'plant', name: 'Office Pi', devices: [front, canteen],
      status: {
        hostname: 'office-pi', spool,
        ports: [
          { device_id: 'zkteco:192.168.10.24:4370', kind: 'zkteco', port: '192.168.10.24:4370', product: 'SpeedFace-V5L',
            serial_number: 'CN8R2134500127', stable_id: true, present: true, discovered_by: 'scan' },
          { device_id: 'zkteco:192.168.10.21:4370', kind: 'zkteco', port: '192.168.10.21:4370', stable_id: true, present: true,
            zkteco: { serial_number: 'SN21', model: 'K40', firmware: 'Ver 6.60', users: 214, punches: 12431, punch_capacity: 100000,
              clock: '2026-12-02T08:57:20', last_punch: '2026-12-02T08:57:13' } },
          { device_id: 'zkteco:192.168.10.23:4370', kind: 'zkteco', port: '192.168.10.23:4370', stable_id: true, present: true,
            zkteco: { users: 0, punches: 0, punch_capacity: 0, error: 'the clock refused the Comm key' } },
        ],
      },
    },
    live: { connected: true, unrouted: 0, workflows: 1, acked: 40 },
  }
}

const punches = [
  { type: 'attendance', device_sn: 'SN21', user_id: '1024', name: 'Siti Rahma', uid: 7, time: '2026-12-02T08:57:13+07:00',
    state: 'check_in', state_code: 0, verify: 'face', verify_code: 15, work_code: 0, received_at: '2026-12-02T01:57:14Z' },
  { type: 'attendance', device_sn: 'SN21', user_id: '1188', uid: 9, time: '2026-12-02T08:12:55+07:00',
    state: 'check_out', state_code: 1, verify: 'password', verify_code: 0, work_code: 0, received_at: '2026-12-02T01:12:56Z' },
]

let saved: any[] = []
let current: any
let latest: any[] = punches

beforeEach(() => {
  saved = []
  current = agent()
  latest = punches
  signInAs('Editor')
  server.use(
    http.get('/api/agents/:id', () => HttpResponse.json(current)),
    http.put('/api/agents/:id', async ({ request }) => {
      const body: any = await request.json()
      saved.push(body)
      current = { ...current, agent: { ...current.agent, devices: body.devices } }
      return HttpResponse.json(current)
    }),
    http.get('/api/agents/:id/devices/:device/punches', () => HttpResponse.json({ punches: latest })),
  )
})

const wrap = (ui: React.ReactNode) => render(
  <MantineProvider>
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
      <ConfirmProvider>{ui}</ConfirmProvider>
    </QueryClientProvider>
  </MantineProvider>,
)

describe('ZKTeco clocks on the agent page', () => {
  it('lists a clock the scan found with its model and serial number', async () => {
    wrap(<AgentDetailPage />)
    const found = await screen.findByRole('list', { name: 'Found devices' })
    expect(within(found).getByText('Found by the ZKTeco scan · 192.168.10.24:4370 · SpeedFace-V5L · SN CN8R2134500127')).toBeInTheDocument()
  })

  it('claims it with a Comm key and names, and says no biometric data is read', async () => {
    const user = userEvent.setup()
    wrap(<AgentDetailPage />)
    const found = await screen.findByRole('list', { name: 'Found devices' })
    await user.click(within(found).getByRole('button', { name: /claim/i }))
    const dialog = await screen.findByRole('dialog', { name: /claim device/i })
    expect(within(dialog).getByText('No biometric data is read')).toBeInTheDocument()
    expect(within(dialog).queryByText(/cut the stream into records/i)).toBeNull()
    await user.type(within(dialog).getByLabelText(/^comm key/i), '246810')
    await user.click(within(dialog).getByRole('switch', { name: /put names on punches/i }))
    await user.click(within(dialog).getByRole('button', { name: 'Save device' }))

    await waitFor(() => expect(saved).toHaveLength(1))
    expect(saved[0].devices[2]).toEqual({
      device_id: 'zkteco:192.168.10.24:4370', kind: 'zkteco', name: 'SpeedFace-V5L', enabled: true, framing: { kind: '' },
      zkteco: { address: '192.168.10.24:4370', comm_key: '246810', time_zone: browserZone, live: true, check_interval_s: 60, read_users: true },
    })
  })

  it('keeps a saved Comm key when the clock is edited without typing one', async () => {
    const user = userEvent.setup()
    wrap(<AgentDetailPage />)
    await user.click(await screen.findByRole('button', { name: 'More for Front door clock' }))
    await user.click(await screen.findByRole('menuitem', { name: 'Edit' }))
    const dialog = await screen.findByRole('dialog', { name: 'Edit device' })
    expect(within(dialog).getByLabelText(/^comm key/i)).toHaveAttribute('placeholder', expect.stringMatching(/saved/i))
    await user.click(within(dialog).getByRole('button', { name: 'Save device' }))
    await waitFor(() => expect(saved).toHaveLength(1))
    expect(saved[0].devices[0].zkteco.comm_key).toBeUndefined()
    expect(saved[0].devices[0].zkteco.comm_key_set).toBeUndefined()
  })

  it('shows each claimed clock as it last answered, and opens its page', async () => {
    wrap(<AgentDetailPage />)
    const claimed = await screen.findByRole('list', { name: 'Claimed devices' })
    expect(within(claimed).getByText('ZKTeco · 192.168.10.21 · live punches')).toBeInTheDocument()
    expect(within(claimed).getByText('Last punch 2026-12-02 08:57:13')).toBeInTheDocument()
    expect(within(claimed).getByText('Cannot read')).toBeInTheDocument()
    expect(within(claimed).getByText('the clock refused the Comm key')).toBeInTheDocument()
    expect(within(claimed).getByRole('link', { name: /front door clock/i }))
      .toHaveAttribute('href', '/agents/ag1/devices/zkteco:192.168.10.21:4370')
  })
})

describe('a clock page', () => {
  it('shows what the clock reported and its latest punches as a flow gets them', async () => {
    const user = userEvent.setup()
    wrap(<ClockPage />)
    expect(await screen.findByRole('heading', { name: 'Front door clock' })).toBeInTheDocument()
    expect(screen.getByText('K40')).toBeInTheDocument()
    expect(screen.getByText('12,431 of 100,000')).toBeInTheDocument()
    const table = await screen.findByRole('table', { name: 'Latest punches' })
    expect(within(table).getByText('Siti Rahma · 1024')).toBeInTheDocument()
    expect(within(table).getByText('1188')).toBeInTheDocument()
    const json = screen.getByLabelText('The message a flow receives')
    expect(json.textContent).toContain('"name": "Siti Rahma"')
    await user.click(within(table).getByText('1188'))
    expect(screen.getByLabelText('The message a flow receives').textContent).toContain('"user_id": "1188"')
  })

  it('says when there are no punches yet', async () => {
    latest = []
    wrap(<ClockPage />)
    expect(await screen.findByText(/no punches since/i)).toBeInTheDocument()
  })
})
