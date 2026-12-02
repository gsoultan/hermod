import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import { AgentSourceConfig } from '@/components/workflow/Source/AgentSourceConfig'
import { AgentSinkConfig } from '@/components/workflow/Sink/AgentSinkConfig'
import { SOURCE_TYPES } from '@/components/forms/SourceForm'
import { SINK_TYPES, configComponents } from '@/components/forms/SinkForm'
import { NODE_CATEGORIES } from '@/pages/workflows/WorkflowEditor/constants/nodeCategories'
import { requirementsFor } from '@/lib/connectorRequirements'

/**
 * The Agent source (type agent) reads the devices of a hermod-agent into a
 * flow, and the Agent device sink (type agent) sends one of a device's saved
 * commands per message. The engine built both (internal/factory, case
 * "agent"); neither could be picked in a form or in the editor.
 */

const spool = { waiting: 0, bytes: 0, dropped: 0, oversize_dropped: 0 }
const agents = [{
  agent: {
    id: 'ag1', vhost: 'plant', name: 'Line 1 Pi', status: { spool },
    devices: [
      { device_id: 'usb:1', kind: 'serial', name: 'esp32', enabled: true, serial: { baud_rate: 115200 }, framing: { kind: 'line' } },
      { device_id: 'tcp:scale', kind: 'tcp', name: 'scale', enabled: true, tcp: { address: '10.0.0.9:4001', mode: 'client' }, framing: { kind: 'line' },
        allow_commands: true, commands: [{ name: 'tare', payload: 'T\\r\\n' }, { name: 'set', payload: 'S {{target}}\\r\\n' }] },
    ],
  },
  live: { connected: true, unrouted: 0, workflows: 0, acked: 0 },
}]

beforeEach(() => {
  signInAs('Editor')
  server.use(http.get('/api/vhosts/:vhost/agents', ({ params }) => HttpResponse.json(params.vhost === 'plant' ? agents : [])))
})

const wrap = (ui: React.ReactNode) => render(
  <MantineProvider>
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>
  </MantineProvider>,
)

describe('the agent connectors can be picked', () => {
  it('offers the Agent source and the Agent device sink in the forms and the editor', () => {
    expect(SOURCE_TYPES.some((t) => t.value === 'agent')).toBe(true)
    expect(SINK_TYPES.some((t) => t.value === 'agent')).toBe(true)
    // Its own form, not the database one SinkWizard falls back to.
    expect(configComponents.agent).toBeDefined()
    expect(configComponents.agent).not.toBe(configComponents.database)
    const palette = NODE_CATEGORIES.flatMap((c: any) => c.items.map((i: any) => `${i.type}:${i.subType}`))
    expect(palette).toContain('source:agent')
    expect(palette).toContain('sink:agent')
  })

  it('asks for what the factory needs before the connection step is left', () => {
    expect(requirementsFor('source', 'agent').map((r) => r.key)).toEqual(['agent_id'])
    expect(requirementsFor('sink', 'agent').map((r) => r.key)).toEqual(['agent_id', 'device_id', 'command'])
  })
})

describe('Agent source', () => {
  it('picks an agent of the vhost and the devices to read', async () => {
    const updateConfig = vi.fn()
    const user = userEvent.setup()
    const { rerender } = wrap(<AgentSourceConfig vhost="plant" config={{}} updateConfig={updateConfig} />)

    await user.click(await screen.findByRole('combobox', { name: /^agent/i }))
    await user.click(await screen.findByRole('option', { name: /Line 1 Pi/, hidden: true }))
    expect(updateConfig).toHaveBeenCalledWith('agent_id', 'ag1')

    rerender(
      <MantineProvider>
        <QueryClientProvider client={new QueryClient()}>
          <AgentSourceConfig vhost="plant" config={{ agent_id: 'ag1' }} updateConfig={updateConfig} />
        </QueryClientProvider>
      </MantineProvider>,
    )
    await user.click(await screen.findByRole('combobox', { name: /^devices/i }))
    await user.click(await screen.findByRole('option', { name: /scale/, hidden: true }))
    expect(updateConfig).toHaveBeenCalledWith('devices', 'tcp:scale')
  })

  it('needs the virtual host first', () => {
    wrap(<AgentSourceConfig vhost="" config={{}} updateConfig={() => {}} />)
    expect(screen.getByText(/choose the virtual host/i)).toBeInTheDocument()
  })
})

describe('Agent device sink', () => {
  it('offers only devices that take commands, then their commands, and names the fields a command fills', async () => {
    const updateConfig = vi.fn()
    const user = userEvent.setup()
    wrap(<AgentSinkConfig vhost="plant" config={{ agent_id: 'ag1', device_id: 'tcp:scale', command: 'set' }} updateConfig={updateConfig} />)

    await user.click(await screen.findByRole('combobox', { name: /^device/i }))
    expect(await screen.findByRole('option', { name: /scale/, hidden: true })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: /esp32/, hidden: true })).toBeNull()
    await waitFor(() => expect(screen.getByText(/Fills \{\{target\}\} from each message/)).toBeInTheDocument())
  })
})
