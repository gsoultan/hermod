import { apiFetch } from '@/api'
import type { Tone } from '@/components/rows'

/**
 * hermod-agent as the UI sees it: the agents of a vhost, the devices each one
 * found, and the settings of the devices a user has claimed.
 *
 * The shapes follow internal/storage/agents.go and agent_commands.go, and the
 * calls internal/agenthub/transport/http/agents.go. The server checks every
 * setting again when it is saved (storage.ValidateAgentDevices) and answers
 * with what is wrong, so the forms show that answer rather than repeat every
 * rule here.
 */

export type DeviceKind = 'serial' | 'tcp' | 'udp' | 'modbus' | 'hid'

export interface AgentSerial {
  baud_rate: number
  data_bits?: number
  parity?: string
  stop_bits?: string
}

export interface AgentTCP {
  address: string
  mode: 'client' | 'listen' | string
}

export interface AgentUDP {
  address: string
  allow_from?: string[]
}

export interface AgentModbusRead {
  name: string
  table: string
  address: number
  count: number
}

export interface AgentModbus {
  transport: 'tcp' | 'rtu' | string
  address?: string
  unit_id?: number
  poll_interval_ms?: number
  timeout_ms?: number
  reads: AgentModbusRead[]
}

export interface AgentHID {
  mode: 'keyboard' | 'raw' | string
}

export interface AgentFraming {
  kind: string
  delimiter_hex?: string
  length?: number
  start_hex?: string
  end_hex?: string
  prefix_size?: number
  idle_ms?: number
  max_record_bytes?: number
}

export interface AgentCommand {
  name: string
  payload: string
  encoding?: string
  reply_timeout_ms?: number
}

export interface AgentDevice {
  device_id: string
  kind: DeviceKind | string
  name?: string
  enabled: boolean
  serial?: AgentSerial
  tcp?: AgentTCP
  udp?: AgentUDP
  modbus?: AgentModbus
  hid?: AgentHID
  framing: AgentFraming
  allow_commands?: boolean
  commands?: AgentCommand[]
}

export interface AgentPort {
  device_id: string
  kind: string
  port?: string
  vid?: string
  pid?: string
  serial_number?: string
  product?: string
  stable_id: boolean
  present: boolean
  discovered_by?: string
  service?: string
}

export interface AgentSpool {
  waiting: number
  bytes: number
  oldest_at?: string
  dropped: number
  oversize_dropped: number
}

export interface AgentStatus {
  hostname?: string
  os?: string
  arch?: string
  version?: string
  accepts_updates?: boolean
  last_seen_at?: string
  ports?: AgentPort[]
  spool: AgentSpool
}

export interface Agent {
  id: string
  vhost: string
  name: string
  devices: AgentDevice[] | null
  status: AgentStatus
  created_by?: string
  created_at?: string
  updated_at?: string
}

export interface AgentLive {
  connected: boolean
  connected_at?: string
  unrouted: number
  workflows: number
  acked: number
}

/** An agent and whether it is connected to this Hermod now. */
export interface AgentView {
  agent: Agent
  live: AgentLive
}

export interface CommandResult {
  replied: boolean
  reply?: string
  reply_hex?: string
}

export const DEVICE_KINDS: { value: DeviceKind; label: string }[] = [
  { value: 'serial', label: 'Serial (USB, RS-232, RS-485)' },
  { value: 'tcp', label: 'TCP (LAN or Wi-Fi)' },
  { value: 'udp', label: 'UDP datagrams' },
  { value: 'modbus', label: 'Modbus (TCP or RTU)' },
  { value: 'hid', label: 'USB HID (barcode scanner)' },
]

/** A vhost an agent can belong to: a real one, not the "every vhost" filter. */
export function isAgentVHost(vhost: string | undefined | null): vhost is string {
  return !!vhost && vhost !== 'all'
}

export const agentsKey = (vhost: string) => ['agents', vhost] as const
export const agentKey = (id: string) => ['agent', id] as const

const vhostAgentsUrl = (vhost: string) => `/api/vhosts/${encodeURIComponent(vhost)}/agents`
const agentUrl = (id: string) => `/api/agents/${encodeURIComponent(id)}`

// silent: each screen shows a refusal where it happened.
export async function listAgents(vhost: string, signal?: AbortSignal): Promise<AgentView[]> {
  const res = await apiFetch(vhostAgentsUrl(vhost), { signal, silent: true })
  return ((await res.json()) ?? []) as AgentView[]
}

export async function getAgent(id: string, signal?: AbortSignal): Promise<AgentView> {
  const res = await apiFetch(agentUrl(id), { signal, silent: true })
  return (await res.json()) as AgentView
}

/** Adds an agent; the answer is the only one that carries its token. */
export async function createAgent(vhost: string, name: string): Promise<AgentView & { token: string }> {
  const res = await apiFetch(vhostAgentsUrl(vhost), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name }),
    silent: true,
  })
  return res.json()
}

export async function saveAgent(id: string, name: string, devices: AgentDevice[]): Promise<AgentView> {
  const res = await apiFetch(agentUrl(id), {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name, devices: devices.map(cleanDevice) }),
    silent: true,
  })
  return res.json()
}

/** A new token, which revokes the old one and disconnects the agent. */
export async function replaceAgentToken(id: string): Promise<string> {
  const res = await apiFetch(`${agentUrl(id)}/token`, { method: 'POST', silent: true })
  return ((await res.json()) as { token: string }).token
}

export async function deleteAgent(id: string): Promise<void> {
  await apiFetch(agentUrl(id), { method: 'DELETE', silent: true })
}

export async function runAgentCommand(id: string, device: string, command: string, fields: Record<string, unknown>): Promise<CommandResult> {
  const res = await apiFetch(`${agentUrl(id)}/devices/${encodeURIComponent(device)}/commands/${encodeURIComponent(command)}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ fields }),
    silent: true,
  })
  return res.json()
}

const seen = (iso?: string) => !!iso && !iso.startsWith('0001-')

/** Connected, offline, or never connected: the one state a row shows. */
export function agentState(v: AgentView): { tone: Tone; label: string } {
  if (v.live.connected) return { tone: 'ok', label: 'Connected' }
  if (seen(v.agent.status?.last_seen_at)) return { tone: 'warn', label: 'Offline' }
  return { tone: 'off', label: 'Not connected yet' }
}

/** "pi-line1 · linux/arm64 · v0.3.1": the machine the agent last reported. */
export function machineLine(s: AgentStatus | undefined): string {
  if (!s) return 'Has not reported yet'
  const parts: string[] = []
  if (s.hostname) parts.push(s.hostname)
  if (s.os) parts.push(s.arch ? `${s.os}/${s.arch}` : s.os)
  if (s.version) parts.push(s.version.startsWith('v') ? s.version : `v${s.version}`)
  return parts.length ? parts.join(' · ') : 'Has not reported yet'
}

/** A timestamp as these screens show it; storage's zero time is "never". */
export function when(iso?: string): string {
  if (!seen(iso)) return 'Never'
  const d = new Date(iso as string)
  return Number.isNaN(d.getTime()) ? 'Never' : d.toLocaleString()
}

/** Settings for a device of this kind that the user adds by hand. */
export function newDevice(kind: DeviceKind): AgentDevice {
  const base = { device_id: '', kind, name: '', enabled: true }
  switch (kind) {
    case 'serial':
      return { ...base, serial: { baud_rate: 9600 }, framing: { kind: 'line' } }
    case 'tcp':
      return { ...base, tcp: { address: '', mode: 'client' }, framing: { kind: 'line' } }
    case 'udp':
      return { ...base, udp: { address: '0.0.0.0:5005' }, framing: { kind: '' } }
    case 'modbus':
      return {
        ...base,
        framing: { kind: '' },
        modbus: {
          transport: 'tcp', address: '', unit_id: 1, poll_interval_ms: 1000, timeout_ms: 1000,
          reads: [{ name: 'value', table: 'holding_registers', address: 0, count: 1 }],
        },
      }
    case 'hid':
      return { ...base, hid: { mode: 'keyboard' }, framing: { kind: '' } }
  }
}

/** Settings to start from for a device the agent found by itself. */
export function deviceFromPort(p: AgentPort): AgentDevice {
  const kind = (['serial', 'tcp', 'udp', 'modbus', 'hid'].includes(p.kind) ? p.kind : 'serial') as DeviceKind
  const d: AgentDevice = { ...newDevice(kind), device_id: p.device_id, name: p.product ?? '' }
  if (d.tcp) d.tcp = { ...d.tcp, address: p.port ?? '' }
  if (d.modbus) d.modbus = { ...d.modbus, address: p.port ?? '' }
  return d
}

/** The devices the agent found that nobody has claimed. */
export function unclaimedPorts(a: Agent): AgentPort[] {
  const claimed = new Set((a.devices ?? []).map((d) => d.device_id))
  return (a.status?.ports ?? []).filter((p) => !claimed.has(p.device_id))
}

const nonEmpty = <T extends object>(o: T): T => {
  const out = { ...o } as Record<string, unknown>
  for (const [k, v] of Object.entries(out)) {
    if (v === '' || v === undefined || v === null || (Array.isArray(v) && v.length === 0)) delete out[k]
  }
  return out as T
}

/**
 * The device as the server takes it: the settings of its own kind and no
 * other (a Modbus RTU device keeps its serial line), framing only where a
 * byte stream is cut into records, and its commands only while they are
 * allowed.
 */
export function cleanDevice(d: AgentDevice): AgentDevice {
  const out: AgentDevice = {
    device_id: d.device_id.trim(),
    kind: d.kind,
    enabled: d.enabled,
    framing: { kind: '' },
  }
  if (d.name?.trim()) out.name = d.name.trim()
  const rtu = d.kind === 'modbus' && d.modbus?.transport === 'rtu'
  if ((d.kind === 'serial' || rtu) && d.serial) out.serial = nonEmpty(d.serial)
  if (d.kind === 'tcp' && d.tcp) out.tcp = { ...d.tcp, address: d.tcp.address.trim() }
  if (d.kind === 'udp' && d.udp) out.udp = nonEmpty({ ...d.udp, address: d.udp.address.trim() })
  if (d.kind === 'hid' && d.hid) out.hid = d.hid
  if (d.kind === 'modbus' && d.modbus) {
    const m = nonEmpty({ ...d.modbus })
    if (rtu) delete m.address
    m.reads = d.modbus.reads ?? []
    out.modbus = m
  }
  if (d.kind === 'serial' || d.kind === 'tcp') out.framing = { ...nonEmpty(d.framing), kind: d.framing?.kind ?? '' }
  if (d.allow_commands) {
    out.allow_commands = true
    out.commands = (d.commands ?? []).map((c) => nonEmpty(c))
  }
  return out
}

const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? '' : 's'}`

/** "Serial · 9600 baud", "Modbus TCP · 10.0.0.20:502 · 2 reads". */
export function describeDevice(d: AgentDevice): string {
  switch (d.kind) {
    case 'serial':
      return `Serial · ${d.serial?.baud_rate ?? 0} baud`
    case 'tcp':
      return d.tcp?.mode === 'listen' ? `TCP · listens on ${d.tcp.address}` : `TCP · connects to ${d.tcp?.address ?? ''}`
    case 'udp':
      return `UDP · listens on ${d.udp?.address ?? ''}`
    case 'modbus': {
      const reads = plural(d.modbus?.reads?.length ?? 0, 'read')
      return d.modbus?.transport === 'rtu'
        ? `Modbus RTU · unit ${d.modbus.unit_id ?? 1} · ${reads}`
        : `Modbus TCP · ${d.modbus?.address ?? ''} · ${reads}`
    }
    case 'hid':
      return `USB HID · ${d.hid?.mode || 'keyboard'}`
    default:
      return d.kind
  }
}

/** "USB serial · /dev/ttyUSB0 · FT232R", for a device the agent found. */
export function describePort(p: AgentPort): string {
  const how = p.discovered_by === 'mdns' ? `Found by mDNS${p.service ? ` (${p.service})` : ''}`
    : p.discovered_by === 'scan' ? 'Found by the Modbus scan'
    : p.kind === 'hid' ? 'USB HID' : p.kind === 'serial' ? 'Serial port' : p.kind.toUpperCase()
  return [how, p.port, p.product].filter(Boolean).join(' · ')
}

/** The {{field}} placeholders a command template fills from a message. */
export function placeholders(payload: string): string[] {
  const out: string[] = []
  for (const m of payload.matchAll(/\{\{\s*([A-Za-z0-9_.]+)\s*\}\}/g)) {
    if (!out.includes(m[1])) out.push(m[1])
  }
  return out
}
