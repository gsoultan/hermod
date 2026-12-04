import { useState } from 'react'
import {
  ActionIcon, Alert, Button, Group, Loader, Menu, Modal, Paper, SimpleGrid, Stack, Text, TextInput, Title,
} from '@mantine/core'
import {
  IconAlertCircle, IconBarcode, IconCpu, IconDots, IconEdit, IconFingerprint, IconKey, IconNetwork, IconPlayerPause, IconPlayerPlay,
  IconPlus, IconTerminal2, IconTrash, IconUsb,
} from '@tabler/icons-react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useParams } from '@tanstack/react-router'
import { getSessionRole } from '@/auth/session'
import { canEditRole } from '@/auth/roles'
import { useConfirm } from '@/components/common/ConfirmProvider'
import { EmptyState, PageHeader, Row, RowList, StatePill } from '@/components/rows'
import {
  agentKey, agentState, agentsKey, deleteAgent, describeDevice, describePort, deviceFromPort, getAgent, newDevice,
  replaceAgentToken, saveAgent, unclaimedPorts, when, zktecoStatus, type Agent, type AgentDevice, type AgentPort, type AgentView, type DeviceKind,
} from '@/lib/agents'
import { AgentToken } from './AgentToken'
import { DeviceFormModal } from './DeviceFormModal'
import { RunCommandModal } from './RunCommandModal'

const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? '' : 's'}`

function bytes(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`
  return `${(n / 1024 / 1024).toFixed(1)} MiB`
}

const KIND_ICON = {
  serial: IconUsb, hid: IconBarcode, tcp: IconNetwork, udp: IconNetwork, modbus: IconCpu, zkteco: IconFingerprint,
} as Record<string, typeof IconUsb>

/**
 * Where a claimed device stands, and a word on it: a clock says when it last
 * punched, or why it cannot be read.
 */
function deviceState(a: Agent, d: AgentDevice, present: Set<string>): { tone: 'ok' | 'warn' | 'off'; label: string; note?: string } {
  if (!d.enabled) return { tone: 'off', label: 'Paused' }
  if (d.kind === 'zkteco') {
    const st = zktecoStatus(a, d.device_id)
    if (st?.error) return { tone: 'warn', label: 'Cannot read', note: st.error }
    return { tone: 'ok', label: 'Reading', note: st?.last_punch ? `Last punch ${st.last_punch.replace('T', ' ')}` : undefined }
  }
  if ((d.kind === 'serial' || d.kind === 'hid') && !present.has(d.device_id)) return { tone: 'warn', label: 'Not plugged in' }
  return { tone: 'ok', label: 'Reading' }
}

/** The kinds a found device may be claimed as: a serial port can also carry Modbus RTU. */
function kindsFor(p: AgentPort): DeviceKind[] {
  if (p.kind === 'serial') return ['serial', 'modbus']
  if (p.kind === 'tcp') return ['tcp', 'modbus']
  return [p.kind as DeviceKind]
}

export function Fact({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <Stack gap={2}>
      <Text size="xs" c="dimmed" tt="uppercase" fw={600}>{label}</Text>
      <Text size="sm">{value}</Text>
    </Stack>
  )
}

type Editing = { title: string; device: AgentDevice; kinds?: DeviceKind[]; idLocked: boolean; replaces?: string }

/**
 * One agent: the machine it runs on, its spool, the devices it found and the
 * devices claimed on it. Claiming a device is what makes the agent read it.
 */
export function AgentDetailPage() {
  const { agentId } = useParams({ strict: false }) as { agentId: string }
  const navigate = useNavigate()
  const confirm = useConfirm()
  const queryClient = useQueryClient()
  const canEdit = canEditRole(getSessionRole())
  const [editing, setEditing] = useState<Editing | null>(null)
  const [commandFor, setCommandFor] = useState<AgentDevice | null>(null)
  const [token, setToken] = useState<string | null>(null)
  const [renaming, setRenaming] = useState<string | null>(null)

  const { data: view, isLoading, error } = useQuery({
    queryKey: agentKey(agentId),
    queryFn: ({ signal }) => getAgent(agentId, signal),
    retry: false,
    refetchInterval: 10_000,
  })

  const save = useMutation({
    mutationFn: ({ name, devices }: { name: string; devices: AgentDevice[] }) => saveAgent(agentId, name, devices),
    onSuccess: (saved: AgentView) => {
      queryClient.setQueryData(agentKey(agentId), saved)
      queryClient.invalidateQueries({ queryKey: agentsKey(saved.agent.vhost) })
    },
  })
  const newToken = useMutation({ mutationFn: () => replaceAgentToken(agentId), onSuccess: setToken })
  const remove = useMutation({
    mutationFn: () => deleteAgent(agentId),
    onSuccess: () => navigate({ to: '/connections', search: { tab: 'agents' } as any }),
  })

  if (isLoading) return <Group justify="center" p="xl"><Loader size="sm" /><Text size="sm" c="dimmed">Loading the agent…</Text></Group>
  if (error || !view) {
    return (
      <>
        <PageHeader title="Agent" back={{ to: '/connections', search: { tab: 'agents' }, label: 'Back to connections' }} />
        <Alert color="red" icon={<IconAlertCircle size="1rem" />} title="The agent could not be loaded">{(error as Error)?.message}</Alert>
      </>
    )
  }

  const a = view.agent
  const devices = a.devices ?? []
  const state = agentState(view)
  const found = unclaimedPorts(a)
  const present = new Set((a.status?.ports ?? []).filter((p) => p.present).map((p) => p.device_id))

  const saveDevices = (next: AgentDevice[], name = a.name) => save.mutateAsync({ name, devices: next })
  const saveOne = (d: AgentDevice, replaces?: string) => {
    const at = devices.findIndex((x) => x.device_id === (replaces ?? d.device_id))
    return saveDevices(at >= 0 ? devices.map((x, i) => (i === at ? d : x)) : [...devices, d])
  }

  const askToken = async () => {
    const ok = await confirm({
      title: 'Issue a new token',
      message: `Give ${a.name} a new token?`,
      consequence: 'The old token stops working at once and the agent is disconnected until it is given the new one.',
      confirmLabel: 'Issue new token',
      danger: true,
    })
    if (ok) newToken.mutate()
  }
  const askDelete = async () => {
    const ok = await confirm({
      title: 'Delete agent',
      message: `Delete ${a.name} from ${a.vhost}?`,
      consequence: 'The agent is disconnected and its token stops working. Flows that read its devices get nothing more from it.',
      confirmLabel: 'Delete agent',
      danger: true,
    })
    if (ok) remove.mutate()
  }
  const askRemove = async (d: AgentDevice) => {
    const ok = await confirm({
      title: 'Remove device',
      message: `Stop reading ${d.name || d.device_id} and forget its settings?`,
      consequence: 'Its commands go with it. A device the agent found is listed again under Found devices.',
      confirmLabel: 'Remove device',
      danger: true,
    })
    if (ok) saveDevices(devices.filter((x) => x.device_id !== d.device_id)).catch(() => {})
  }

  const spool = a.status?.spool
  return (
    <>
      <PageHeader
        title={a.name}
        back={{ to: '/connections', search: { tab: 'agents' }, label: 'Back to connections' }}
        meta={<Group gap="md"><StatePill tone={state.tone}>{state.label}</StatePill><Text size="sm" c="dimmed">{a.vhost}</Text></Group>}
        actions={canEdit && (
          <>
            <Button variant="default" leftSection={<IconKey size="1rem" />} onClick={askToken}>New token</Button>
            <Button leftSection={<IconPlus size="1rem" />} onClick={() => setEditing({ title: 'Add device', device: newDevice('tcp'), idLocked: false })}>Add device</Button>
            <Menu position="bottom-end" withArrow shadow="md">
              <Menu.Target>
                <ActionIcon aria-label={`More for ${a.name}`} variant="default" size="lg"><IconDots size="1rem" /></ActionIcon>
              </Menu.Target>
              <Menu.Dropdown>
                <Menu.Item leftSection={<IconEdit size="1rem" />} onClick={() => setRenaming(a.name)}>Rename</Menu.Item>
                <Menu.Item color="red" leftSection={<IconTrash size="1rem" />} onClick={askDelete}>Delete agent</Menu.Item>
              </Menu.Dropdown>
            </Menu>
          </>
        )}
      />

      <Stack gap="xl">
        {(save.error || newToken.error || remove.error) && (
          <Alert color="red" icon={<IconAlertCircle size="1rem" />} title="That did not work">
            {((save.error || newToken.error || remove.error) as Error).message}
          </Alert>
        )}

        <Paper withBorder radius="md" p={{ base: 'md', sm: 'lg' }}>
          <SimpleGrid cols={{ base: 2, sm: 3, md: 4 }} spacing="lg" verticalSpacing="md">
            <Fact label="Host" value={a.status?.hostname || '—'} />
            <Fact label="Platform" value={a.status?.os ? `${a.status.os}/${a.status.arch ?? ''}` : '—'} />
            <Fact label="Version" value={a.status?.version || '—'} />
            <Fact label="Updates" value={a.status?.accepts_updates ? 'Installs new releases' : 'Off'} />
            <Fact label="Last seen" value={view.live.connected ? 'Now' : when(a.status?.last_seen_at)} />
            <Fact label="Waiting on disk" value={plural(spool?.waiting ?? 0, 'record')} />
            <Fact label="Spool size" value={bytes(spool?.bytes ?? 0)} />
            <Fact label="Dropped" value={plural((spool?.dropped ?? 0) + (spool?.oversize_dropped ?? 0), 'record')} />
            <Fact label="Flows reading it" value={view.live.workflows} />
            <Fact label="Not read by any flow" value={plural(view.live.unrouted, 'record')} />
          </SimpleGrid>
        </Paper>

        <Stack gap="sm">
          <Title order={2} size="h4">Found devices</Title>
          <Text size="sm" c="dimmed" mt={-8}>
            What the agent found by itself: serial and USB ports, HID scanners, and LAN devices it saw by mDNS, the Modbus scan or the ZKTeco scan. Claim one to read it.
          </Text>
          {found.length === 0 ? (
            <Paper withBorder radius={12}>
              <EmptyState
                title={a.status?.ports?.length ? 'Every device it found is claimed' : 'Nothing found yet'}
                detail={view.live.connected
                  ? 'Plug a device in and it appears here within a few seconds. A TCP or UDP device on the network is added with Add device.'
                  : 'The agent lists its devices once it connects. A device on the network can be added now with Add device.'}
              />
            </Paper>
          ) : (
            <RowList aria-label="Found devices">
              {found.map((p) => (
                <Row
                  key={p.device_id}
                  icon={KIND_ICON[p.kind] ?? IconUsb}
                  title={p.product || p.device_id}
                  detail={describePort(p)}
                  state={<StatePill tone={p.present ? 'ok' : 'off'}>{p.present ? 'Present' : 'Not present'}</StatePill>}
                  action={canEdit ? (
                    <Button size="xs" variant="light" aria-label={`Claim ${p.product || p.device_id}`}
                      onClick={() => setEditing({ title: 'Claim device', device: deviceFromPort(p), kinds: kindsFor(p), idLocked: true })}>
                      Claim
                    </Button>
                  ) : undefined}
                />
              ))}
            </RowList>
          )}
        </Stack>

        <Stack gap="sm">
          <Title order={2} size="h4">Claimed devices</Title>
          <Text size="sm" c="dimmed" mt={-8}>
            The devices the agent reads. A flow reads them with the Agent source, and sends them commands with the Agent device sink.
          </Text>
          {devices.length === 0 ? (
            <Paper withBorder radius={12}>
              <EmptyState title="No devices claimed yet" detail="Claim a device the agent found, or add one on the network." />
            </Paper>
          ) : (
            <RowList aria-label="Claimed devices">
              {devices.map((d) => {
                const { tone, label, note } = deviceState(a, d, present)
                const clock = d.kind === 'zkteco'
                const canRun = !!d.allow_commands && (d.commands?.length ?? 0) > 0
                return (
                  <Row
                    key={d.device_id}
                    icon={KIND_ICON[d.kind] ?? IconUsb}
                    title={d.name || d.device_id}
                    detail={describeDevice(d)}
                    state={
                      <Group gap="md" wrap="nowrap">
                        <StatePill tone={tone}>{label}</StatePill>
                        {note && <Text size="sm" c="dimmed" truncate="end" maw={260}>{note}</Text>}
                        {canRun && <Text size="sm" c="dimmed" style={{ whiteSpace: 'nowrap' }}>{plural(d.commands!.length, 'command')}</Text>}
                      </Group>
                    }
                    to={clock ? '/agents/$agentId/devices/$deviceId' : undefined}
                    params={clock ? { agentId, deviceId: d.device_id } : undefined}
                    onOpen={canEdit && !clock ? () => setEditing({ title: 'Edit device', device: d, idLocked: false, replaces: d.device_id }) : undefined}
                    action={canEdit ? (
                      <Menu position="bottom-end" withArrow shadow="md">
                        <Menu.Target>
                          <ActionIcon aria-label={`More for ${d.name || d.device_id}`} variant="subtle" color="gray"><IconDots size="1rem" /></ActionIcon>
                        </Menu.Target>
                        <Menu.Dropdown>
                          <Menu.Item leftSection={<IconEdit size="1rem" />} onClick={() => setEditing({ title: 'Edit device', device: d, idLocked: false, replaces: d.device_id })}>Edit</Menu.Item>
                          {canRun && <Menu.Item leftSection={<IconTerminal2 size="1rem" />} onClick={() => setCommandFor(d)}>Run a command</Menu.Item>}
                          <Menu.Item
                            leftSection={d.enabled ? <IconPlayerPause size="1rem" /> : <IconPlayerPlay size="1rem" />}
                            onClick={() => saveOne({ ...d, enabled: !d.enabled }).catch(() => {})}
                          >
                            {d.enabled ? 'Pause' : 'Resume'}
                          </Menu.Item>
                          <Menu.Item color="red" leftSection={<IconTrash size="1rem" />} onClick={() => askRemove(d)}>Remove</Menu.Item>
                        </Menu.Dropdown>
                      </Menu>
                    ) : undefined}
                  />
                )
              })}
            </RowList>
          )}
        </Stack>
      </Stack>

      {editing && (
        <DeviceFormModal
          key={editing.replaces ?? editing.device.device_id}
          opened
          title={editing.title}
          initial={editing.device}
          kinds={editing.kinds}
          idLocked={editing.idLocked}
          onClose={() => setEditing(null)}
          onSave={(d) => saveOne(d, editing.replaces)}
        />
      )}
      {commandFor && <RunCommandModal key={commandFor.device_id} agentId={agentId} device={commandFor} onClose={() => setCommandFor(null)} />}
      <Modal opened={!!token} onClose={() => setToken(null)} title="New token" centered size="lg">
        {token && (
          <Stack gap="md">
            <AgentToken token={token} />
            <Group justify="flex-end"><Button onClick={() => setToken(null)}>Done</Button></Group>
          </Stack>
        )}
      </Modal>
      <Modal opened={renaming !== null} onClose={() => setRenaming(null)} title="Rename agent" centered>
        <form onSubmit={(e) => { e.preventDefault(); if (renaming?.trim()) saveDevices(devices, renaming.trim()).then(() => setRenaming(null)).catch(() => {}) }}>
          <Stack gap="md">
            <TextInput label="Name" value={renaming ?? ''} onChange={(e) => setRenaming(e.currentTarget.value)} maxLength={128} required data-autofocus />
            <Group justify="flex-end">
              <Button variant="default" onClick={() => setRenaming(null)}>Cancel</Button>
              <Button type="submit" loading={save.isPending} disabled={!renaming?.trim()}>Save name</Button>
            </Group>
          </Stack>
        </form>
      </Modal>
    </>
  )
}
