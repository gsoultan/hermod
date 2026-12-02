import { useState } from 'react'
import {
  ActionIcon, Alert, Button, Divider, Group, Input, Modal, NumberInput, PasswordInput, SegmentedControl, Select, Stack, Switch,
  TagsInput, Text, TextInput, Tooltip,
} from '@mantine/core'
import { IconAlertCircle, IconPlus, IconShieldCheck, IconTrash } from '@tabler/icons-react'
import { FormRow } from '@/components/common/FormRow'
import {
  DEVICE_KINDS, newDevice, timeZones, type AgentCommand, type AgentDevice, type AgentFraming, type AgentModbusRead, type AgentZKTeco,
  type DeviceKind,
} from '@/lib/agents'

const FRAMINGS = [
  { value: 'line', label: 'One record per line (LF, CR or CRLF)' },
  { value: 'delimiter', label: 'Ends with a delimiter' },
  { value: 'fixed_length', label: 'Fixed length' },
  { value: 'start_end', label: 'Between start and end bytes (such as STX and ETX)' },
  { value: 'length_prefix', label: 'Length prefix' },
  { value: 'idle_gap', label: 'Ends after a quiet gap' },
]

const MODBUS_TABLES = [
  { value: 'holding_registers', label: 'Holding registers' },
  { value: 'input_registers', label: 'Input registers' },
  { value: 'coils', label: 'Coils' },
  { value: 'discrete_inputs', label: 'Discrete inputs' },
]

/** Kinds that take commands: the agent writes them to a serial or TCP link, or as a Modbus write. */
const COMMAND_KINDS = new Set(['serial', 'tcp', 'modbus'])

const num = (v: string | number) => (typeof v === 'number' ? v : v === '' ? undefined : Number(v))

interface DeviceFormModalProps {
  opened: boolean
  title: string
  initial: AgentDevice
  /** The kinds this device may be; one of them when the agent found it. */
  kinds?: DeviceKind[]
  /** The id is fixed for a device the agent reported or one already claimed. */
  idLocked?: boolean
  onClose: () => void
  /** Saves the agent with this device; a refusal is shown in the form. */
  onSave: (device: AgentDevice) => Promise<unknown>
}

/**
 * The settings of one claimed device, for every kind the agent reads. What
 * the server refuses is shown here, with its own words. It is mounted for one
 * device and starts from `initial`.
 */
export function DeviceFormModal({ opened, title, initial, kinds, idLocked, onClose, onSave }: DeviceFormModalProps) {
  const [d, setD] = useState<AgentDevice>(initial)
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)

  const set = (patch: Partial<AgentDevice>) => { setD((cur) => ({ ...cur, ...patch })); setError(null) }
  const changeKind = (kind: DeviceKind) => {
    const fresh = newDevice(kind)
    const next: AgentDevice = { ...fresh, device_id: d.device_id, name: d.name, enabled: d.enabled }
    // A serial port can carry Modbus RTU: keep its line settings.
    if (kind === 'modbus' && d.serial) next.modbus = { ...fresh.modbus!, transport: 'rtu', address: '' }
    if (kind === 'modbus' && d.serial) next.serial = d.serial
    if (kind === 'modbus' && d.tcp) next.modbus = { ...fresh.modbus!, address: d.tcp.address }
    if (kind === 'zkteco' && d.tcp) next.zkteco = { ...fresh.zkteco!, address: d.tcp.address }
    setD(next)
    setError(null)
  }

  const submit = async (event: React.FormEvent) => {
    event.preventDefault()
    if (!d.device_id.trim()) { setError('Give the device an id, such as tcp:scale.'); return }
    setSaving(true)
    try {
      await onSave(d)
      onClose()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setSaving(false)
    }
  }

  const kindOptions = DEVICE_KINDS.filter((k) => !kinds || kinds.includes(k.value))
  const framed = d.kind === 'serial' || d.kind === 'tcp'

  return (
    <Modal opened={opened} onClose={onClose} title={title} centered size="lg">
      <form onSubmit={submit} noValidate>
        <Stack gap="md">
          <FormRow cols={2}>
            <Select
              label="Kind"
              data={kindOptions}
              value={d.kind}
              onChange={(v) => v && changeKind(v as DeviceKind)}
              allowDeselect={false}
              disabled={kindOptions.length < 2}
            />
            <TextInput
              label="Device ID"
              description={idLocked ? 'As the agent reported it.' : 'Any id you choose, such as tcp:scale.'}
              placeholder="tcp:scale"
              value={d.device_id}
              onChange={(e) => set({ device_id: e.currentTarget.value })}
              disabled={idLocked}
              required
              maxLength={512}
            />
          </FormRow>
          <FormRow cols={2}>
            <TextInput
              label="Name"
              description="Flows see it as the message's table."
              placeholder="scale"
              value={d.name ?? ''}
              onChange={(e) => set({ name: e.currentTarget.value })}
              maxLength={128}
            />
            <Switch
              mt="lg"
              label="Read this device"
              description="Off keeps the settings and leaves the device alone."
              checked={d.enabled}
              onChange={(e) => set({ enabled: e.currentTarget.checked })}
            />
          </FormRow>

          {d.kind === 'serial' && <SerialFields d={d} set={set} />}
          {d.kind === 'tcp' && (
            <FormRow cols={2}>
              <Select
                label="Connection"
                data={[{ value: 'client', label: 'The agent connects to the device' }, { value: 'listen', label: 'The device connects to the agent' }]}
                value={d.tcp?.mode ?? 'client'}
                onChange={(v) => set({ tcp: { address: d.tcp?.address ?? '', mode: v ?? 'client' } })}
                allowDeselect={false}
              />
              <TextInput
                label="Address"
                description={d.tcp?.mode === 'listen' ? 'The host and port to listen on. It must name a host.' : 'The device host and port, such as an ESP32 on Wi-Fi.'}
                placeholder={d.tcp?.mode === 'listen' ? '192.168.1.10:4001' : '10.0.0.5:4001'}
                value={d.tcp?.address ?? ''}
                onChange={(e) => set({ tcp: { mode: d.tcp?.mode ?? 'client', address: e.currentTarget.value } })}
                required
              />
            </FormRow>
          )}
          {d.kind === 'udp' && (
            <FormRow cols={2}>
              <TextInput
                label="Address"
                description="The host and port to receive datagrams on. Each datagram is one record."
                placeholder="192.168.1.10:5005"
                value={d.udp?.address ?? ''}
                onChange={(e) => set({ udp: { ...d.udp, address: e.currentTarget.value } })}
                required
              />
              <TagsInput
                label="Allowed senders"
                description="Addresses or CIDR ranges. Empty keeps every sender."
                placeholder="192.168.1.0/24"
                value={d.udp?.allow_from ?? []}
                onChange={(v) => set({ udp: { address: d.udp?.address ?? '', allow_from: v } })}
              />
            </FormRow>
          )}
          {d.kind === 'modbus' && d.modbus && <ModbusFields d={d} set={set} />}
          {d.kind === 'hid' && (
            <Select
              label="Read as"
              description="Linux only. The agent takes the device for itself, so a scan is not typed into the window that has focus."
              data={[{ value: 'keyboard', label: 'Keystrokes: one record per Enter (a barcode scanner)' }, { value: 'raw', label: 'Raw: one record per report' }]}
              value={d.hid?.mode || 'keyboard'}
              onChange={(v) => set({ hid: { mode: v ?? 'keyboard' } })}
              allowDeselect={false}
            />
          )}

          {d.kind === 'zkteco' && <ZKTecoFields d={d} set={set} />}
          {framed && <FramingFields framing={d.framing} onChange={(framing) => set({ framing })} />}
          {COMMAND_KINDS.has(d.kind) && <CommandFields d={d} set={set} />}

          {error && (
            <Alert color="red" icon={<IconAlertCircle size="1rem" />} title="The device was not saved">{error}</Alert>
          )}
          <Group justify="flex-end">
            <Button variant="default" onClick={onClose}>Cancel</Button>
            <Button type="submit" loading={saving}>Save device</Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  )
}

type FieldsProps = { d: AgentDevice; set: (patch: Partial<AgentDevice>) => void }

function SerialFields({ d, set }: FieldsProps) {
  const s = d.serial ?? { baud_rate: 9600 }
  const put = (patch: Partial<typeof s>) => set({ serial: { ...s, ...patch } })
  return (
    <>
      <Divider label="Serial line" labelPosition="left" />
      <FormRow cols={2}>
        <NumberInput label="Baud rate" min={1} allowDecimal={false} value={s.baud_rate} onChange={(v) => put({ baud_rate: num(v) ?? 0 })} required />
        <Select label="Data bits" data={['8', '7', '6', '5']} value={String(s.data_bits || 8)} onChange={(v) => put({ data_bits: v === '8' ? undefined : Number(v) })} allowDeselect={false} />
      </FormRow>
      <FormRow cols={2}>
        <Select label="Parity" data={['none', 'even', 'odd', 'mark', 'space']} value={s.parity || 'none'} onChange={(v) => put({ parity: v === 'none' ? undefined : v ?? undefined })} allowDeselect={false} />
        <Select label="Stop bits" data={['1', '1.5', '2']} value={s.stop_bits || '1'} onChange={(v) => put({ stop_bits: v === '1' ? undefined : v ?? undefined })} allowDeselect={false} />
      </FormRow>
    </>
  )
}

function ModbusFields({ d, set }: FieldsProps) {
  const m = d.modbus!
  const put = (patch: Partial<typeof m>) => set({ modbus: { ...m, ...patch } })
  const putRead = (i: number, patch: Partial<AgentModbusRead>) => put({ reads: m.reads.map((r, j) => (j === i ? { ...r, ...patch } : r)) })
  const rtu = m.transport === 'rtu'
  return (
    <>
      <Divider label="Modbus" labelPosition="left" />
      <FormRow cols={2}>
        <Select
          label="Transport"
          data={[{ value: 'tcp', label: 'Modbus TCP (on the network)' }, { value: 'rtu', label: 'Modbus RTU (on a serial port)' }]}
          value={m.transport}
          onChange={(v) => {
            const transport = v ?? 'tcp'
            set({ modbus: { ...m, transport }, serial: transport === 'rtu' ? d.serial ?? { baud_rate: 9600 } : d.serial })
          }}
          allowDeselect={false}
        />
        {rtu ? (
          <Text size="xs" c="dimmed" mt="lg">The device id must be a serial port the agent reported. Set its line below.</Text>
        ) : (
          <TextInput label="Address" description="Host and port, usually 502." placeholder="10.0.0.20:502" value={m.address ?? ''} onChange={(e) => put({ address: e.currentTarget.value })} required />
        )}
      </FormRow>
      {rtu && <SerialFields d={d} set={set} />}
      <FormRow cols={3}>
        <NumberInput label="Unit ID" min={0} max={247} allowDecimal={false} value={m.unit_id ?? 1} onChange={(v) => put({ unit_id: num(v) })} />
        <NumberInput label="Poll every (ms)" description="At least 100." min={100} allowDecimal={false} value={m.poll_interval_ms ?? 1000} onChange={(v) => put({ poll_interval_ms: num(v) })} />
        <NumberInput label="Timeout (ms)" min={1} allowDecimal={false} value={m.timeout_ms ?? 1000} onChange={(v) => put({ timeout_ms: num(v) })} />
      </FormRow>
      <Text size="sm" fw={600}>Reads on every poll</Text>
      <Text size="xs" c="dimmed" mt={-8}>
        Each poll is one record with each read's values in order, such as {'{"power":[12,3456]}'}. Addresses start at 0; one read takes up to 125 registers or 2000 coils.
      </Text>
      {m.reads.map((r, i) => (
        <Group key={i} gap="xs" align="flex-end" wrap="nowrap">
          <TextInput aria-label={`Read ${i + 1} name`} label={i === 0 ? 'Name' : undefined} value={r.name} onChange={(e) => putRead(i, { name: e.currentTarget.value })} style={{ flex: 2 }} />
          <Select aria-label={`Read ${i + 1} table`} label={i === 0 ? 'Table' : undefined} data={MODBUS_TABLES} value={r.table} onChange={(v) => putRead(i, { table: v ?? 'holding_registers' })} allowDeselect={false} style={{ flex: 2 }} />
          <NumberInput aria-label={`Read ${i + 1} start address`} label={i === 0 ? 'Start' : undefined} min={0} max={65535} allowDecimal={false} value={r.address} onChange={(v) => putRead(i, { address: num(v) ?? 0 })} style={{ flex: 1 }} />
          <NumberInput aria-label={`Read ${i + 1} count`} label={i === 0 ? 'Count' : undefined} min={1} allowDecimal={false} value={r.count} onChange={(v) => putRead(i, { count: num(v) ?? 1 })} style={{ flex: 1 }} />
          <Tooltip label="Remove this read">
            <ActionIcon variant="subtle" color="red" aria-label={`Remove read ${i + 1}`} onClick={() => put({ reads: m.reads.filter((_, j) => j !== i) })} disabled={m.reads.length === 1} mb={4}>
              <IconTrash size="1rem" />
            </ActionIcon>
          </Tooltip>
        </Group>
      ))}
      <Group>
        <Button variant="light" size="xs" leftSection={<IconPlus size="0.9rem" />} onClick={() => put({ reads: [...m.reads, { name: `value${m.reads.length + 1}`, table: 'holding_registers', address: 0, count: 1 }] })}>
          Add a read
        </Button>
      </Group>
    </>
  )
}

function FramingFields({ framing, onChange }: { framing: AgentFraming; onChange: (f: AgentFraming) => void }) {
  const kind = framing.kind || 'line'
  const put = (patch: Partial<AgentFraming>) => onChange({ ...framing, ...patch })
  return (
    <>
      <Divider label="Records" labelPosition="left" />
      <FormRow cols={2}>
        <Select label="Cut the stream into records" data={FRAMINGS} value={kind} onChange={(v) => onChange({ kind: v ?? 'line', max_record_bytes: framing.max_record_bytes })} allowDeselect={false} />
        <NumberInput label="Largest record (bytes)" description="Longer records are dropped and counted. Empty is 64 KiB." min={1} max={1048576} allowDecimal={false} value={framing.max_record_bytes ?? ''} onChange={(v) => put({ max_record_bytes: num(v) })} />
      </FormRow>
      {kind === 'delimiter' && <TextInput label="Delimiter (hex)" placeholder="0d0a" description="CR LF is 0d0a." value={framing.delimiter_hex ?? ''} onChange={(e) => put({ delimiter_hex: e.currentTarget.value })} required />}
      {kind === 'fixed_length' && <NumberInput label="Length (bytes)" min={1} allowDecimal={false} value={framing.length ?? ''} onChange={(v) => put({ length: num(v) })} required />}
      {kind === 'start_end' && (
        <FormRow cols={2}>
          <TextInput label="Start bytes (hex)" placeholder="02" value={framing.start_hex ?? ''} onChange={(e) => put({ start_hex: e.currentTarget.value })} required />
          <TextInput label="End bytes (hex)" placeholder="03" value={framing.end_hex ?? ''} onChange={(e) => put({ end_hex: e.currentTarget.value })} required />
        </FormRow>
      )}
      {kind === 'length_prefix' && (
        <Select label="Prefix size" data={[{ value: '1', label: '1 byte' }, { value: '2', label: '2 bytes' }, { value: '4', label: '4 bytes' }]} value={String(framing.prefix_size ?? 2)} onChange={(v) => put({ prefix_size: Number(v) })} allowDeselect={false} />
      )}
      {kind === 'idle_gap' && <NumberInput label="Quiet gap (ms)" min={1} allowDecimal={false} value={framing.idle_ms ?? ''} onChange={(v) => put({ idle_ms: num(v) })} required />}
    </>
  )
}

function CommandFields({ d, set }: FieldsProps) {
  const commands = d.commands ?? []
  const put = (next: AgentCommand[]) => set({ commands: next })
  const putOne = (i: number, patch: Partial<AgentCommand>) => put(commands.map((c, j) => (j === i ? { ...c, ...patch } : c)))
  const modbus = d.kind === 'modbus'
  return (
    <>
      <Divider label="Commands" labelPosition="left" />
      <Switch
        label="Allow commands"
        description="Flows and the Run a command button may send this device the commands saved here, and only those. The agent checks this too."
        checked={!!d.allow_commands}
        onChange={(e) => set({ allow_commands: e.currentTarget.checked })}
      />
      {d.allow_commands && (
        <>
          <Text size="xs" c="dimmed">
            {modbus
              ? 'A command is one write: holding <address> <value>... or coil <address> <on|off>.... {{field}} is filled from the message.'
              : 'Text understands \\r, \\n, \\t and \\xHH; hex is the bytes. {{field}} is filled from the message that sends it.'}
          </Text>
          {commands.map((c, i) => (
            <Group key={i} gap="xs" align="flex-end" wrap="nowrap">
              <TextInput aria-label={`Command ${i + 1} name`} label={i === 0 ? 'Name' : undefined} placeholder="tare" value={c.name} onChange={(e) => putOne(i, { name: e.currentTarget.value })} style={{ flex: 2 }} />
              {!modbus && (
                <Select aria-label={`Command ${i + 1} encoding`} label={i === 0 ? 'As' : undefined} data={[{ value: 'text', label: 'Text' }, { value: 'hex', label: 'Hex' }]} value={c.encoding || 'text'} onChange={(v) => putOne(i, { encoding: v === 'text' ? undefined : v ?? undefined })} allowDeselect={false} style={{ flex: 1 }} />
              )}
              <TextInput aria-label={`Command ${i + 1} payload`} label={i === 0 ? 'Payload' : undefined} placeholder={modbus ? 'holding 40 {{value}}' : 'T\\r\\n'} value={c.payload} onChange={(e) => putOne(i, { payload: e.currentTarget.value })} style={{ flex: 4 }} styles={{ input: { fontFamily: 'var(--mantine-font-family-monospace)' } }} />
              {!modbus && (
                <NumberInput aria-label={`Command ${i + 1} reply wait`} label={i === 0 ? 'Wait for reply (ms)' : undefined} placeholder="0" min={0} max={60000} allowDecimal={false} value={c.reply_timeout_ms ?? ''} onChange={(v) => putOne(i, { reply_timeout_ms: num(v) })} style={{ flex: 2 }} />
              )}
              <Tooltip label="Remove this command">
                <ActionIcon variant="subtle" color="red" aria-label={`Remove command ${i + 1}`} onClick={() => put(commands.filter((_, j) => j !== i))} mb={4}>
                  <IconTrash size="1rem" />
                </ActionIcon>
              </Tooltip>
            </Group>
          ))}
          <Group>
            <Button variant="light" size="xs" leftSection={<IconPlus size="0.9rem" />} onClick={() => put([...commands, { name: '', payload: '' }])}>
              Add a command
            </Button>
          </Group>
        </>
      )}
    </>
  )
}

/**
 * A ZKTeco clock: where it is, its Comm key and zone, and how to read it.
 * The Comm key is write-only, so a saved one is shown only as saved.
 */
function ZKTecoFields({ d, set }: FieldsProps) {
  const z: AgentZKTeco = d.zkteco ?? { address: '' }
  const put = (patch: Partial<AgentZKTeco>) => set({ zkteco: { ...z, ...patch } })
  return (
    <>
      <Divider label="Connection" labelPosition="left" />
      <FormRow cols={2}>
        <TextInput
          label="Address"
          description="host:port. Most clocks use port 4370."
          placeholder="192.168.1.201:4370"
          value={z.address}
          onChange={(e) => put({ address: e.currentTarget.value })}
          required
        />
        <Input.Wrapper label="Protocol" description="UDP only for old black and white models.">
          <SegmentedControl
            fullWidth
            aria-label="Protocol"
            data={[{ value: 'tcp', label: 'TCP' }, { value: 'udp', label: 'UDP' }]}
            value={z.udp ? 'udp' : 'tcp'}
            onChange={(v) => put({ udp: v === 'udp' })}
          />
        </Input.Wrapper>
      </FormRow>
      <FormRow cols={2}>
        <PasswordInput
          label="Comm key"
          description="Menu, Comm., Comm Key on the clock. Empty when it has none."
          placeholder={z.comm_key_set ? 'Saved. Type a new one to replace it, 0 to clear it.' : 'None'}
          value={z.comm_key ?? ''}
          onChange={(e) => put({ comm_key: e.currentTarget.value })}
          inputMode="numeric"
          autoComplete="off"
          maxLength={6}
        />
        <Select
          label="Device time zone"
          description="The clock stores times without a zone."
          data={timeZones(z.time_zone)}
          value={z.time_zone || 'UTC'}
          onChange={(v) => put({ time_zone: v === 'UTC' ? '' : v ?? '' })}
          searchable
          allowDeselect={false}
        />
      </FormRow>
      <Divider label="Reading" labelPosition="left" />
      <Switch
        label="Send punches as they happen"
        description="The clock tells the agent the moment someone punches. Off reads the log on each check only."
        checked={!!z.live}
        onChange={(e) => put({ live: e.currentTarget.checked })}
      />
      <Switch
        label="Put names on punches"
        description="Also reads the user list (PIN and name) every hour. Passwords are never read."
        checked={!!z.read_users}
        onChange={(e) => put({ read_users: e.currentTarget.checked })}
      />
      <FormRow cols={2}>
        <NumberInput
          label="Check the log every (s)"
          description="Catches punches missed while offline. At least 10."
          min={10}
          allowDecimal={false}
          value={z.check_interval_s ?? 60}
          onChange={(v) => put({ check_interval_s: num(v) })}
        />
        <Input.Wrapper label="Start from" description="Where the first read begins.">
          <SegmentedControl
            fullWidth
            aria-label="Start from"
            data={[{ value: 'new', label: 'New punches only' }, { value: 'all', label: 'Everything' }]}
            value={z.from_start ? 'all' : 'new'}
            onChange={(v) => put({ from_start: v === 'all' })}
          />
        </Input.Wrapper>
      </FormRow>
      <Alert color="teal" variant="light" icon={<IconShieldCheck size="1rem" />} title="No biometric data is read">
        Only attendance punches are read: user ID, time, in or out, and how they verified. Fingerprint, face, palm and
        finger-vein templates, passwords and photos never leave the clock, and Hermod never clears or changes it.
      </Alert>
    </>
  )
}
