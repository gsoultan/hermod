import { describe, expect, it } from 'vitest'
import {
  cleanDevice, clockFacts, describeDevice, describePort, deviceFromPort, newDevice, zktecoStatus,
  type Agent, type AgentDevice,
} from '@/lib/agents'

/**
 * A ZKTeco attendance clock as the Agents screens show and save it. The Comm
 * key is write-only on the server: the form never has it, so an empty key must
 * not be sent as a change.
 */

const browserZone = Intl.DateTimeFormat().resolvedOptions().timeZone

describe('a ZKTeco clock', () => {
  it('starts with live punches, a 60 s log check and the browser zone', () => {
    expect(newDevice('zkteco')).toEqual({
      device_id: '', kind: 'zkteco', name: '', enabled: true, framing: { kind: '' },
      zkteco: { address: '', live: true, check_interval_s: 60, time_zone: browserZone },
    })
  })

  it('is claimed from the ZKTeco scan at the address it answered on', () => {
    const d = deviceFromPort({ device_id: 'zkteco:192.168.10.24:4370', kind: 'zkteco', port: '192.168.10.24:4370',
      product: 'SpeedFace-V5L', serial_number: 'CN8R2134500127', stable_id: true, present: true, discovered_by: 'scan' })
    expect(d.zkteco?.address).toBe('192.168.10.24:4370')
    expect(d.name).toBe('SpeedFace-V5L')
  })

  it('says how it was found and which clock it is', () => {
    expect(describePort({ device_id: 'zkteco:192.168.10.24:4370', kind: 'zkteco', port: '192.168.10.24:4370',
      product: 'SpeedFace-V5L', serial_number: 'CN8R2134500127', stable_id: true, present: true, discovered_by: 'scan' }))
      .toBe('Found by the ZKTeco scan · 192.168.10.24:4370 · SpeedFace-V5L · SN CN8R2134500127')
    expect(describePort({ device_id: 'modbus:10.0.0.20:502', kind: 'modbus', port: '10.0.0.20:502', stable_id: true, present: true, discovered_by: 'scan' }))
      .toBe('Found by the Modbus scan · 10.0.0.20:502')
  })

  it('is described by address and how it reads', () => {
    const d = { ...newDevice('zkteco'), zkteco: { address: '192.168.10.21', live: true } } as AgentDevice
    expect(describeDevice(d)).toBe('ZKTeco · 192.168.10.21 · live punches')
    expect(describeDevice({ ...d, zkteco: { address: '192.168.10.22', live: false, check_interval_s: 0 } })).toBe('ZKTeco · 192.168.10.22 · every 60 s')
  })

  it('saves its own settings and no framing, and leaves an untouched key out', () => {
    const d: AgentDevice = {
      device_id: ' zkteco:10.0.0.9:4370 ', kind: 'zkteco', name: ' Lobby ', enabled: true, framing: { kind: 'line' },
      tcp: { address: 'x', mode: 'client' },
      zkteco: { address: ' 10.0.0.9 ', udp: false, comm_key: '', comm_key_set: true, time_zone: 'Asia/Jakarta', live: true, check_interval_s: 60, read_users: false, from_start: false },
    }
    expect(cleanDevice(d)).toEqual({
      device_id: 'zkteco:10.0.0.9:4370', kind: 'zkteco', name: 'Lobby', enabled: true, framing: { kind: '' },
      zkteco: { address: '10.0.0.9', udp: false, time_zone: 'Asia/Jakarta', live: true, check_interval_s: 60, read_users: false, from_start: false },
    })
    expect(cleanDevice({ ...d, zkteco: { ...d.zkteco!, comm_key: ' 246810 ' } }).zkteco?.comm_key).toBe('246810')
  })

  it('reads what the clock reported from the agent status', () => {
    const a = {
      id: 'a1', vhost: 'plant', name: 'Office', devices: [],
      status: { spool: { waiting: 0, bytes: 0, dropped: 0, oversize_dropped: 0 }, ports: [{
        device_id: 'zkteco:10.0.0.9:4370', kind: 'zkteco', stable_id: true, present: true,
        zkteco: { serial_number: 'SN1', model: 'K40', firmware: 'Ver 6.60', users: 214, punches: 12431, punch_capacity: 100000,
          clock: '2026-12-02T08:57:20', last_punch: '2026-12-02T08:57:13' },
      }] },
    } as Agent
    const st = zktecoStatus(a, 'zkteco:10.0.0.9:4370')
    expect(st?.model).toBe('K40')
    expect(zktecoStatus(a, 'other')).toBeUndefined()
    expect(clockFacts(st)).toEqual([
      ['Model', 'K40'], ['Serial number', 'SN1'], ['Firmware', 'Ver 6.60'], ['Device clock', '2026-12-02 08:57:20'],
      ['Punches on device', '12,431 of 100,000'], ['Users on device', '214'], ['Last punch', '2026-12-02 08:57:13'],
    ])
    expect(clockFacts(undefined)).toEqual([])
  })
})
