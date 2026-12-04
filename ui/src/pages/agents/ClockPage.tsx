import { useState } from 'react'
import {
  Alert, Box, Button, Code, CopyButton, Group, Loader, Paper, SimpleGrid, Stack, Table, Text, Title,
} from '@mantine/core'
import { IconAlertCircle, IconEdit, IconInfoCircle } from '@tabler/icons-react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { getSessionRole } from '@/auth/session'
import { canEditRole } from '@/auth/roles'
import { EmptyState, PageHeader, StatePill } from '@/components/rows'
import {
  agentKey, clockFacts, getAgent, recentPunches, saveAgent, zktecoStatus, type AgentDevice, type AgentView, type Punch,
} from '@/lib/agents'
import { DeviceFormModal } from './DeviceFormModal'
import { Fact } from './AgentDetailPage'

const words = (s?: string) => (s ? s.charAt(0).toUpperCase() + s.slice(1).replaceAll('_', ' ') : '—')
const person = (p: Punch) => (p.name ? `${p.name} · ${p.user_id}` : p.user_id ?? '—')
/** The clock's own wall time of the punch, "08:57:13". */
const clockTime = (p: Punch) => p.time?.slice(11, 19) ?? '—'

/** The punch as the Agent source hands it to a flow. */
function message(agentId: string, d: AgentDevice, p: Punch): Record<string, unknown> {
  const { received_at, ...punch } = p
  return { agent_id: agentId, device_id: d.device_id, device: d.name || undefined, received_at, ...punch }
}

/**
 * A ZKTeco clock claimed on an agent: what it last reported, and its latest
 * punches beside the message a flow receives for the one selected.
 */
export function ClockPage() {
  const { agentId, deviceId } = useParams({ strict: false }) as { agentId: string; deviceId: string }
  const queryClient = useQueryClient()
  const canEdit = canEditRole(getSessionRole())
  const [selected, setSelected] = useState(0)
  const [editing, setEditing] = useState(false)

  const { data: view, isLoading, error } = useQuery({
    queryKey: agentKey(agentId),
    queryFn: ({ signal }) => getAgent(agentId, signal),
    retry: false,
    refetchInterval: 10_000,
  })
  const { data: punches = [] } = useQuery({
    queryKey: ['agent-punches', agentId, deviceId],
    queryFn: ({ signal }) => recentPunches(agentId, deviceId, signal),
    retry: false,
    refetchInterval: 5_000,
  })
  const save = useMutation({
    mutationFn: (devices: AgentDevice[]) => saveAgent(agentId, view!.agent.name, devices),
    onSuccess: (saved: AgentView) => queryClient.setQueryData(agentKey(agentId), saved),
  })

  const back = { to: `/agents/${agentId}`, label: view?.agent.name ?? 'Back to the agent' }
  if (isLoading) return <Group justify="center" p="xl"><Loader size="sm" /><Text size="sm" c="dimmed">Loading the clock…</Text></Group>
  const devices = view?.agent.devices ?? []
  const d = devices.find((x) => x.device_id === deviceId)
  if (error || !view || !d) {
    return (
      <>
        <PageHeader title="Clock" back={back} />
        <Alert color="red" icon={<IconAlertCircle size="1rem" />} title="The clock could not be loaded">
          {(error as Error)?.message ?? 'The agent has no such device.'}
        </Alert>
      </>
    )
  }

  const st = zktecoStatus(view.agent, deviceId)
  const tone = !d.enabled ? 'off' : st?.error ? 'warn' : 'ok'
  const label = !d.enabled ? 'Paused' : st?.error ? 'Cannot read' : 'Reading'
  const current = punches[Math.min(selected, punches.length - 1)]
  const json = current ? JSON.stringify(message(agentId, d, current), null, 2) : ''

  return (
    <>
      <PageHeader
        title={d.name || d.device_id}
        back={back}
        meta={<Group gap="md"><StatePill tone={tone}>{label}</StatePill><Text size="sm" c="dimmed">ZKTeco · {d.device_id}</Text></Group>}
        actions={canEdit && <Button variant="default" leftSection={<IconEdit size="1rem" />} onClick={() => setEditing(true)}>Edit</Button>}
      />
      <Stack gap="xl">
        {st?.error && <Alert color="orange" icon={<IconAlertCircle size="1rem" />} title="The agent cannot read this clock">{st.error}</Alert>}
        {save.error && <Alert color="red" icon={<IconAlertCircle size="1rem" />} title="That did not work">{(save.error as Error).message}</Alert>}

        <Paper withBorder radius="md" p={{ base: 'md', sm: 'lg' }}>
          {st ? (
            <SimpleGrid cols={{ base: 2, sm: 3, md: 4 }} spacing="lg" verticalSpacing="md">
              {clockFacts(st).map(([k, v]) => <Fact key={k} label={k} value={v} />)}
            </SimpleGrid>
          ) : (
            <Text size="sm" c="dimmed">The clock has not answered yet. Its model, clock and punch count appear once the agent reads it.</Text>
          )}
        </Paper>

        <Stack gap="sm">
          <Title order={2} size="h4">Latest punches</Title>
          {punches.length === 0 ? (
            <Paper withBorder radius={12}>
              <EmptyState
                title="No punches since Hermod started"
                detail="Each punch the agent sends appears here, newest first. Hermod keeps only the last 20, in memory."
              />
            </Paper>
          ) : (
            <SimpleGrid cols={{ base: 1, md: 2 }} spacing="lg">
              <Stack gap="xs">
                <Text size="xs" c="dimmed" tt="uppercase" fw={600}>As the clock reported them</Text>
                <Paper withBorder radius="md" style={{ overflowX: 'auto' }}>
                  <Table highlightOnHover aria-label="Latest punches" verticalSpacing="xs">
                    <Table.Thead>
                      <Table.Tr><Table.Th>Time</Table.Th><Table.Th>Person</Table.Th><Table.Th>State</Table.Th><Table.Th>Verified by</Table.Th></Table.Tr>
                    </Table.Thead>
                    <Table.Tbody>
                      {punches.map((p, i) => (
                        <Table.Tr
                          key={`${p.time}-${p.user_id}-${i}`}
                          onClick={() => setSelected(i)}
                          aria-selected={i === selected}
                          style={{ cursor: 'pointer' }}
                          bg={i === selected ? 'var(--mantine-primary-color-light)' : undefined}
                        >
                          <Table.Td ff="monospace">{clockTime(p)}</Table.Td>
                          <Table.Td>{person(p)}</Table.Td>
                          <Table.Td>{p.decode_error ? 'Unreadable' : words(p.state)}</Table.Td>
                          <Table.Td c="dimmed">{words(p.verify)}</Table.Td>
                        </Table.Tr>
                      ))}
                    </Table.Tbody>
                  </Table>
                </Paper>
                <Group gap={6} wrap="nowrap" align="flex-start">
                  <IconInfoCircle size="1rem" style={{ flex: 'none', marginTop: 2 }} aria-hidden />
                  <Text size="xs" c="dimmed">Names appear when Put names on punches is on; otherwise a punch carries the user ID only.</Text>
                </Group>
              </Stack>
              <Stack gap="xs">
                <Group justify="space-between">
                  <Text size="xs" c="dimmed" tt="uppercase" fw={600}>The message a flow receives</Text>
                  <CopyButton value={json}>
                    {({ copied, copy }) => <Button size="compact-xs" variant="subtle" onClick={copy}>{copied ? 'Copied' : 'Copy'}</Button>}
                  </CopyButton>
                </Group>
                <Box>
                  <Code block aria-label="The message a flow receives">{json}</Code>
                </Box>
                <Group gap={6} wrap="nowrap" align="flex-start">
                  <IconInfoCircle size="1rem" style={{ flex: 'none', marginTop: 2 }} aria-hidden />
                  <Text size="xs" c="dimmed">
                    The message id is the serial number, user ID and time, so a punch read twice (live and from the log) is the same message.
                  </Text>
                </Group>
              </Stack>
            </SimpleGrid>
          )}
        </Stack>
      </Stack>

      {editing && (
        <DeviceFormModal
          opened
          title="Edit device"
          initial={d}
          idLocked
          onClose={() => setEditing(false)}
          onSave={(next) => save.mutateAsync(devices.map((x) => (x.device_id === d.device_id ? next : x)))}
        />
      )}
    </>
  )
}
