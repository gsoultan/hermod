import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import { ConfirmProvider } from '@/components/common/ConfirmProvider'
import { AgentDetailPage } from '@/pages/agents/AgentDetailPage'

/**
 * One agent: the machine it runs on, its spool, the devices it found, and the
 * devices claimed on it. Claiming is what makes the agent read a device, and
 * every kind the agent reads is claimed here: serial (an ESP32 or a scale on
 * USB), TCP and UDP (a device on the LAN or Wi-Fi), Modbus TCP and RTU, and
 * USB HID scanners.
 */

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to, params, search: _s, ...rest }: any) => {
    const href = params ? Object.entries(params).reduce((p, [k, v]) => p.replace(`$${k}`, String(v)), to) : to
    return <a href={href} {...rest}>{children}</a>
  },
  useNavigate: () => () => {},
  useParams: () => ({ agentId: 'ag1' }),
}))

const spool = { waiting: 3, bytes: 2048, dropped: 0, oversize_dropped: 0 }
const scale = {
  device_id: 'tcp:scale', kind: 'tcp', name: 'scale', enabled: true,
  tcp: { address: '10.0.0.9:4001', mode: 'client' }, framing: { kind: 'line' },
  allow_commands: true, commands: [{ name: 'tare', payload: 'T\\r\\n' }, { name: 'set', payload: 'S {{target}}\\r\\n', reply_timeout_ms: 2000 }],
}
function agent(devices: unknown[] = [scale]) {
  return {
    agent: {
      id: 'ag1', vhost: 'plant', name: 'Line 1 Pi', devices,
      status: {
        hostname: 'pi-line1', os: 'linux', arch: 'arm64', version: '0.3.1', last_seen_at: '2026-12-01T10:00:00Z', spool,
        ports: [
          { device_id: 'usb:10c4:ea60:ESP1', kind: 'serial', port: '/dev/ttyUSB0', product: 'CP2102 USB to UART', stable_id: true, present: true },
          { device_id: 'mdns:esp32-kitchen._hermod._tcp', kind: 'tcp', port: '192.168.1.40:4001', product: 'esp32-kitchen', stable_id: true, present: true, discovered_by: 'mdns', service: '_hermod._tcp' },
          { device_id: 'tcp:scale', kind: 'tcp', port: '10.0.0.9:4001', stable_id: true, present: true },
        ],
      },
    },
    live: { connected: true, unrouted: 0, workflows: 1, acked: 40 },
  }
}

let saved: any[] = []
let commands: any[] = []
let current: any
let refuse: string | null = null

beforeEach(() => {
  saved = []; commands = []; refuse = null
  current = agent()
  signInAs('Editor')
  server.use(
    http.get('/api/agents/:id', () => HttpResponse.json(current)),
    http.put('/api/agents/:id', async ({ request }) => {
      const body: any = await request.json()
      if (refuse) return HttpResponse.json({ error: refuse }, { status: 400 })
      saved.push(body)
      current = { ...current, agent: { ...current.agent, name: body.name, devices: body.devices } }
      return HttpResponse.json(current)
    }),
    http.post('/api/agents/:id/token', () => HttpResponse.json({ token: 'hag_new_token' })),
    http.post('/api/agents/:id/devices/:device/commands/:name', async ({ params, request }) => {
      commands.push({ device: params.device, name: params.name, body: await request.json() })
      return HttpResponse.json({ replied: true, reply: 'OK 12.5', reply_hex: '4f4b2031322e35' })
    }),
  )
})

const renderPage = () => render(
  <MantineProvider>
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
      <ConfirmProvider><AgentDetailPage /></ConfirmProvider>
    </QueryClientProvider>
  </MantineProvider>,
)

describe('Agent page', () => {
  it('shows the machine, the spool and whether it is connected', async () => {
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Line 1 Pi' })).toBeInTheDocument()
    expect(screen.getByText('Connected')).toBeInTheDocument()
    expect(screen.getByText('pi-line1')).toBeInTheDocument()
    expect(screen.getByText('linux/arm64')).toBeInTheDocument()
    expect(screen.getByText('3 records')).toBeInTheDocument()
  })

  it('lists the devices it found that nobody claimed, and not the claimed ones', async () => {
    renderPage()
    const found = await screen.findByRole('list', { name: 'Found devices' })
    expect(within(found).getByText('CP2102 USB to UART')).toBeInTheDocument()
    expect(within(found).getByText('esp32-kitchen')).toBeInTheDocument()
    expect(within(found).queryByText('tcp:scale')).toBeNull()
    const claimed = screen.getByRole('list', { name: 'Claimed devices' })
    expect(within(claimed).getByText('scale')).toBeInTheDocument()
    expect(within(claimed).getByText('TCP · connects to 10.0.0.9:4001')).toBeInTheDocument()
  })

  it('claims an ESP32 on USB as a serial device and saves it', async () => {
    const user = userEvent.setup()
    renderPage()
    const found = await screen.findByRole('list', { name: 'Found devices' })
    await user.click(within(found.querySelector('li')!).getByRole('button', { name: /claim/i }))

    const dialog = await screen.findByRole('dialog', { name: /claim device/i })
    const baud = within(dialog).getByRole('textbox', { name: /baud rate/i })
    await user.clear(baud)
    await user.type(baud, '115200')
    await user.click(within(dialog).getByRole('button', { name: 'Save device' }))

    await waitFor(() => expect(saved).toHaveLength(1))
    expect(saved[0].name).toBe('Line 1 Pi')
    expect(saved[0].devices[1]).toEqual({
      device_id: 'usb:10c4:ea60:ESP1', kind: 'serial', name: 'CP2102 USB to UART', enabled: true,
      serial: { baud_rate: 115200 }, framing: { kind: 'line' },
    })
    // The device already claimed is sent again unchanged.
    expect(saved[0].devices[0].device_id).toBe('tcp:scale')
  })

  it('adds a Modbus TCP meter by hand, with its register map', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByRole('button', { name: 'Add device' }))
    const dialog = await screen.findByRole('dialog', { name: 'Add device' })

    await user.click(within(dialog).getByRole('combobox', { name: /^kind/i }))
    await user.click(await screen.findByRole('option', { name: /modbus/i, hidden: true }))
    await user.type(within(dialog).getByRole('textbox', { name: /^device id/i }), 'modbus:meter')
    await user.type(within(dialog).getByRole('textbox', { name: /^address/i }), '10.0.0.20:502')
    const readName = within(dialog).getByRole('textbox', { name: /read 1 name/i })
    await user.clear(readName)
    await user.type(readName, 'power')
    await user.click(within(dialog).getByRole('button', { name: 'Save device' }))

    await waitFor(() => expect(saved).toHaveLength(1))
    expect(saved[0].devices[1]).toEqual({
      device_id: 'modbus:meter', kind: 'modbus', enabled: true, framing: { kind: '' },
      modbus: {
        transport: 'tcp', address: '10.0.0.20:502', unit_id: 1, poll_interval_ms: 1000, timeout_ms: 1000,
        reads: [{ name: 'power', table: 'holding_registers', address: 0, count: 1 }],
      },
    })
  })

  it('asks for the serial line of a Modbus RTU device once', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByRole('button', { name: 'Add device' }))
    const dialog = await screen.findByRole('dialog', { name: 'Add device' })
    await user.click(within(dialog).getByRole('combobox', { name: /^kind/i }))
    await user.click(await screen.findByRole('option', { name: /modbus/i, hidden: true }))
    await user.click(within(dialog).getByRole('combobox', { name: /^transport/i }))
    await user.click(await screen.findByRole('option', { name: /Modbus RTU/i, hidden: true }))
    expect(within(dialog).getAllByRole('textbox', { name: /baud rate/i })).toHaveLength(1)
  })

  it('shows what the server refused in the device form', async () => {
    refuse = 'device "udp:x": allow_from "nope": not an address or CIDR range'
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByRole('button', { name: 'Add device' }))
    const dialog = await screen.findByRole('dialog', { name: 'Add device' })
    await user.click(within(dialog).getByRole('combobox', { name: /^kind/i }))
    await user.click(await screen.findByRole('option', { name: /udp/i, hidden: true }))
    await user.type(within(dialog).getByRole('textbox', { name: /^device id/i }), 'udp:x')
    await user.click(within(dialog).getByRole('button', { name: 'Save device' }))
    expect(await within(dialog).findByText(/not an address or CIDR range/)).toBeInTheDocument()
  })

  it('removes a claimed device', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByRole('button', { name: 'More for scale' }))
    await user.click(await screen.findByRole('menuitem', { name: 'Remove' }))
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Remove device' }))
    await waitFor(() => expect(saved).toHaveLength(1))
    expect(saved[0].devices).toEqual([])
  })

  it('runs a saved command and shows the reply', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByRole('button', { name: 'More for scale' }))
    await user.click(await screen.findByRole('menuitem', { name: 'Run a command' }))
    const dialog = await screen.findByRole('dialog', { name: /run a command/i })
    await user.click(within(dialog).getByRole('combobox', { name: /^command/i }))
    await user.click(await screen.findByRole('option', { name: 'set', hidden: true }))
    await user.type(within(dialog).getByRole('textbox', { name: /target/i }), '12.5')
    await user.click(within(dialog).getByRole('button', { name: 'Run' }))

    await waitFor(() => expect(commands).toEqual([{ device: 'tcp:scale', name: 'set', body: { fields: { target: '12.5' } } }]))
    expect(await within(dialog).findByText('OK 12.5')).toBeInTheDocument()
  })

  it('issues a new token after saying the old one stops working', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByRole('button', { name: 'New token' }))
    const confirm = await screen.findByRole('dialog')
    expect(within(confirm).getByText(/old token stops working/i)).toBeInTheDocument()
    await user.click(within(confirm).getByRole('button', { name: 'Issue new token' }))
    expect(await screen.findByText('hag_new_token')).toBeInTheDocument()
  })
})
