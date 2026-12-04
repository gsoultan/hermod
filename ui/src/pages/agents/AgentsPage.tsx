import { useMemo, useState } from 'react'
import { ActionIcon, Alert, Group, Loader, Menu, Paper, Select, Stack, Text } from '@mantine/core'
import { IconAlertCircle, IconCpu, IconDots, IconExternalLink, IconTrash } from '@tabler/icons-react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { getSessionRole } from '@/auth/session'
import { canEditRole } from '@/auth/roles'
import { useVHost } from '@/context/VHostContext'
import { useConfirm } from '@/components/common/ConfirmProvider'
import { EmptyState, FilterBar, Row, RowList, StatePill } from '@/components/rows'
import { agentState, agentsKey, deleteAgent, isAgentVHost, listAgents, machineLine, type AgentView } from '@/lib/agents'

const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? '' : 's'}`

/**
 * The Agents tab of Connections: one row per hermod-agent of the vhost, with
 * whether it is connected, the machine it runs on and how many devices it
 * reads. A row opens the agent, where its devices are claimed.
 */
export function AgentsPage() {
  const confirm = useConfirm()
  const queryClient = useQueryClient()
  const canEdit = canEditRole(getSessionRole())
  const { selectedVHost, availableVHosts } = useVHost()
  const [chosen, setChosen] = useState<string | null>(null)
  const vhost = isAgentVHost(selectedVHost) ? selectedVHost : chosen
  const vhostOptions = useMemo(
    () => Array.from(new Set(['default', ...availableVHosts.filter(isAgentVHost)])),
    [availableVHosts],
  )
  const [search, setSearch] = useState('')

  const { data: agents, isLoading, error } = useQuery({
    queryKey: agentsKey(vhost ?? ''),
    queryFn: ({ signal }) => listAgents(vhost as string, signal),
    enabled: !!vhost,
    retry: false,
    refetchInterval: 15_000,
  })

  const remove = useMutation({
    mutationFn: (id: string) => deleteAgent(id),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: agentsKey(vhost as string) }),
  })

  const askDelete = async (v: AgentView) => {
    const ok = await confirm({
      title: 'Delete agent',
      message: `Delete ${v.agent.name} from ${v.agent.vhost}?`,
      consequence: 'The agent is disconnected and its token stops working. Flows that read its devices get nothing more from it.',
      confirmLabel: 'Delete agent',
      danger: true,
    })
    if (ok) remove.mutate(v.agent.id)
  }

  const q = search.trim().toLowerCase()
  const shown = (agents ?? []).filter((v) => !q || v.agent.name.toLowerCase().includes(q) || (v.agent.status?.hostname ?? '').toLowerCase().includes(q))

  return (
    <Stack gap={0}>
      {!isAgentVHost(selectedVHost) && (
        <Select
          label="Virtual host"
          description="An agent belongs to one virtual host."
          placeholder="Select one"
          data={vhostOptions}
          value={chosen}
          onChange={setChosen}
          allowDeselect={false}
          maw={360}
          mb="md"
        />
      )}
      {vhost && (agents?.length ?? 0) > 0 && (
        <FilterBar search={{ value: search, onChange: setSearch, placeholder: 'Search agents' }} />
      )}
      {remove.error && (
        <Alert color="red" icon={<IconAlertCircle size="1rem" />} title="The agent was not deleted" mb="md">
          {(remove.error as Error).message}
        </Alert>
      )}

      {!vhost ? (
        <Paper withBorder radius={12}>
          <EmptyState title="Choose a virtual host" detail="Agents are kept per virtual host. Pick one above to see its agents." />
        </Paper>
      ) : isLoading ? (
        <Group justify="center" p="xl"><Loader size="sm" /><Text size="sm" c="dimmed">Loading agents…</Text></Group>
      ) : error ? (
        <Alert color="red" icon={<IconAlertCircle size="1rem" />} title={`The agents of ${vhost} could not be loaded`}>
          {(error as Error).message}
        </Alert>
      ) : shown.length === 0 ? (
        <Paper withBorder radius={12}>
          <EmptyState
            title={q ? `No agents match "${search.trim()}"` : 'No agents yet'}
            detail={q ? 'Try another name.' : 'An agent runs on a machine next to your devices (USB and serial ports, ESP32 boards, scales, PLCs, scanners on the local network) and sends what they say to your flows. Add one with Add agent.'}
          />
        </Paper>
      ) : (
        <RowList aria-label="Agents">
          {shown.map((v) => {
            const state = agentState(v)
            const devices = v.agent.devices?.length ?? 0
            const waiting = v.agent.status?.spool?.waiting ?? 0
            return (
              <Row
                key={v.agent.id}
                icon={IconCpu}
                title={v.agent.name}
                detail={`${machineLine(v.agent.status)} · ${plural(devices, 'device')}`}
                state={
                  <Group gap="md" wrap="nowrap">
                    <StatePill tone={state.tone}>{state.label}</StatePill>
                    {waiting > 0 && <Text size="sm" c="dimmed" style={{ whiteSpace: 'nowrap' }}>{plural(waiting, 'record')} waiting</Text>}
                  </Group>
                }
                to="/agents/$agentId"
                params={{ agentId: v.agent.id }}
                action={canEdit ? (
                  <Menu position="bottom-end" withArrow shadow="md">
                    <Menu.Target>
                      <ActionIcon aria-label={`More for ${v.agent.name}`} variant="subtle" color="gray"><IconDots size="1rem" /></ActionIcon>
                    </Menu.Target>
                    <Menu.Dropdown>
                      <Menu.Item component={Link} to="/agents/$agentId" params={{ agentId: v.agent.id } as any} leftSection={<IconExternalLink size="1rem" />}>Open</Menu.Item>
                      <Menu.Item color="red" leftSection={<IconTrash size="1rem" />} onClick={() => askDelete(v)}>Delete</Menu.Item>
                    </Menu.Dropdown>
                  </Menu>
                ) : undefined}
              />
            )
          })}
        </RowList>
      )}
    </Stack>
  )
}
