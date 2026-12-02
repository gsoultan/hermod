import { describe, expect, it } from 'vitest'
import {
  agentState, cleanDevice, describeDevice, deviceFromPort, machineLine, newDevice, unclaimedPorts,
  type AgentDevice, type AgentView,
} from '@/lib/agents'

/**
 * What the Agents screens show about an agent and what they save for a
 * device. The server refuses a device that carries the settings of another
 * kind (storage.validateAgentDevice), so what is saved must hold only its own.
 */

const view = (over: Partial<AgentView['agent']> = {}, live: Partial<AgentView['live']> = {}): AgentView => ({
  agent: { id: 'a1', vhost: 'plant', name: 'Line 1 Pi', devices: [], status: { spool: { waiting: 0, bytes: 0, dropped: 0, oversize_dropped: 0 } }, ...over },
  live: { connected: false, unrouted: 0, workflows: 0, acked: 0, ...live },
})

describe('agent state', () => {
  it('is connected while the agent holds a stream to this Hermod', () => {
    expect(agentState(view({}, { connected: true }))).toEqual({ tone: 'ok', label: 'Connected' })
  })
  it('is offline once it has been seen and is not connected now', () => {
    expect(agentState(view({ status: { last_seen_at: '2026-12-01T10:00:00Z', spool: { waiting: 0, bytes: 0, dropped: 0, oversize_dropped: 0 } } })))
      .toEqual({ tone: 'warn', label: 'Offline' })
  })
  it('has never connected when it has not been seen', () => {
    expect(agentState(view())).toEqual({ tone: 'off', label: 'Not connected yet' })
  })
})

describe('machine line', () => {
  it('names the host, the platform and the version', () => {
    expect(machineLine({ hostname: 'pi-line1', os: 'linux', arch: 'arm64', version: '0.3.1', spool: { waiting: 0, bytes: 0, dropped: 0, oversize_dropped: 0 } }))
      .toBe('pi-line1 · linux/arm64 · v0.3.1')
  })
  it('leaves a build that is not a release as it is', () => {
    expect(machineLine({ hostname: 'vm', version: 'dev', spool: { waiting: 0, bytes: 0, dropped: 0, oversize_dropped: 0 } })).toBe('vm · dev')
  })
  it('says the agent has not reported when nothing is known', () => {
    expect(machineLine({ spool: { waiting: 0, bytes: 0, dropped: 0, oversize_dropped: 0 } })).toBe('Has not reported yet')
  })
})

describe('claiming a device the agent found', () => {
  it('reads a serial port line by line at 9600 baud', () => {
    expect(deviceFromPort({ device_id: 'usb:0403:6001:A1', kind: 'serial', port: '/dev/ttyUSB0', product: 'FT232R', stable_id: true, present: true }))
      .toEqual({ device_id: 'usb:0403:6001:A1', kind: 'serial', name: 'FT232R', enabled: true, serial: { baud_rate: 9600 }, framing: { kind: 'line' } })
  })
  it('reads a scanner as keystrokes', () => {
    expect(deviceFromPort({ device_id: 'hid:05e0:1200:S1', kind: 'hid', stable_id: true, present: true }))
      .toEqual({ device_id: 'hid:05e0:1200:S1', kind: 'hid', name: '', enabled: true, hid: { mode: 'keyboard' }, framing: { kind: '' } })
  })
  it('connects to a device found by mDNS at the address it announced', () => {
    expect(deviceFromPort({ device_id: 'mdns:esp32._hermod._tcp', kind: 'tcp', port: '192.168.1.40:4001', product: 'esp32', stable_id: true, present: true, discovered_by: 'mdns' }))
      .toEqual({ device_id: 'mdns:esp32._hermod._tcp', kind: 'tcp', name: 'esp32', enabled: true, tcp: { address: '192.168.1.40:4001', mode: 'client' }, framing: { kind: 'line' } })
  })
  it('polls a Modbus TCP device found by the subnet scan', () => {
    expect(deviceFromPort({ device_id: 'modbus:10.0.0.20:502', kind: 'modbus', port: '10.0.0.20:502', stable_id: true, present: true, discovered_by: 'scan' }))
      .toEqual({
        device_id: 'modbus:10.0.0.20:502', kind: 'modbus', name: '', enabled: true, framing: { kind: '' },
        modbus: { transport: 'tcp', address: '10.0.0.20:502', unit_id: 1, poll_interval_ms: 1000, timeout_ms: 1000, reads: [{ name: 'value', table: 'holding_registers', address: 0, count: 1 }] },
      })
  })
})

describe('found devices not claimed yet', () => {
  it('leaves out what is already claimed', () => {
    const v = view({
      devices: [{ device_id: 'usb:1', kind: 'serial', enabled: true, serial: { baud_rate: 9600 }, framing: { kind: 'line' } }],
      status: {
        spool: { waiting: 0, bytes: 0, dropped: 0, oversize_dropped: 0 },
        ports: [
          { device_id: 'usb:1', kind: 'serial', stable_id: true, present: true },
          { device_id: 'usb:2', kind: 'serial', stable_id: true, present: true },
        ],
      },
    })
    expect(unclaimedPorts(v.agent).map((p) => p.device_id)).toEqual(['usb:2'])
  })
})

describe('a device as it is saved', () => {
  it('keeps only the settings of its own kind', () => {
    const d: AgentDevice = {
      ...newDevice('udp'),
      device_id: 'udp:sensors',
      tcp: { address: '10.0.0.1:1', mode: 'client' },
      serial: { baud_rate: 9600 },
      framing: { kind: 'line' },
    }
    const saved = cleanDevice(d)
    expect(saved.udp).toEqual({ address: '0.0.0.0:5005' })
    expect(saved.tcp).toBeUndefined()
    expect(saved.serial).toBeUndefined()
    expect(saved.framing).toEqual({ kind: '' })
  })
  it('keeps the serial line of a Modbus RTU device and drops it for Modbus TCP', () => {
    const rtu = cleanDevice({ ...newDevice('modbus'), device_id: 'usb:9', serial: { baud_rate: 19200, parity: 'even' }, modbus: { ...newDevice('modbus').modbus!, transport: 'rtu' } })
    expect(rtu.serial).toEqual({ baud_rate: 19200, parity: 'even' })
    expect(rtu.modbus?.address).toBeUndefined()
    const tcp = cleanDevice({ ...newDevice('modbus'), device_id: 'modbus:x', serial: { baud_rate: 19200 } })
    expect(tcp.serial).toBeUndefined()
  })
  it('drops the commands while commands are not allowed, and empty optional values', () => {
    const d = cleanDevice({
      ...newDevice('tcp'), device_id: 'tcp:scale', allow_commands: false,
      commands: [{ name: 'tare', payload: 'T\\r\\n' }],
      udp: { address: '', allow_from: [] },
    })
    expect(d.commands).toBeUndefined()
    expect(d.allow_commands).toBeUndefined()
    expect(d.udp).toBeUndefined()
  })
})

describe('a device in one line', () => {
  it.each<[AgentDevice, string]>([
    [{ device_id: 'usb:1', kind: 'serial', enabled: true, serial: { baud_rate: 9600 }, framing: { kind: 'line' } }, 'Serial · 9600 baud'],
    [{ device_id: 't', kind: 'tcp', enabled: true, tcp: { address: '10.0.0.5:4001', mode: 'client' }, framing: { kind: 'line' } }, 'TCP · connects to 10.0.0.5:4001'],
    [{ device_id: 't', kind: 'tcp', enabled: true, tcp: { address: '0.0.0.0:4001', mode: 'listen' }, framing: { kind: 'line' } }, 'TCP · listens on 0.0.0.0:4001'],
    [{ device_id: 'u', kind: 'udp', enabled: true, udp: { address: '0.0.0.0:5005' }, framing: { kind: '' } }, 'UDP · listens on 0.0.0.0:5005'],
    [{ device_id: 'm', kind: 'modbus', enabled: true, modbus: { transport: 'tcp', address: '10.0.0.20:502', unit_id: 1, reads: [{ name: 'a', table: 'coils', address: 0, count: 1 }, { name: 'b', table: 'coils', address: 1, count: 1 }] }, framing: { kind: '' } }, 'Modbus TCP · 10.0.0.20:502 · 2 reads'],
    [{ device_id: 'm', kind: 'modbus', enabled: true, serial: { baud_rate: 19200 }, modbus: { transport: 'rtu', unit_id: 3, reads: [{ name: 'a', table: 'coils', address: 0, count: 1 }] }, framing: { kind: '' } }, 'Modbus RTU · unit 3 · 1 read'],
    [{ device_id: 'h', kind: 'hid', enabled: true, hid: { mode: 'keyboard' }, framing: { kind: '' } }, 'USB HID · keyboard'],
  ])('%#', (d, line) => {
    expect(describeDevice(d)).toBe(line)
  })
})
