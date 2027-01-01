import { useMemo, useState } from 'react'
import {
  ActionIcon, Alert, Badge, Box, Button, Group, Loader, Paper, Select, Stack, Table, Text, Tooltip,
} from '@mantine/core'
import { IconAlertCircle, IconPencil, IconPlugConnected, IconPlus, IconSparkles, IconTrash } from '@tabler/icons-react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useVHost } from '@/context/VHostContext'
import { useConfirm } from '@/components/common/ConfirmProvider'
import { EmptyState } from '@/components/common/EmptyState'
import { SectionHeader, StatePill } from '@/components/rows'
import { providerLabel } from '@/components/workflow/Transformation/configs/ai/aiProviders'
import { getSessionRole } from '@/auth/session'
import { canEditRole } from '@/auth/roles'
import { isSecretVHost } from '@/lib/vhostSecrets'
import {
  aiConnectionsKey, connectionOf, deleteAIConnection, getAIConnections, placeLabel, testAIConnection,
  type AIConnectionEntry, type AIConnectionsReport,
} from '@/lib/aiConnections'
import { AIConnectionFormModal } from './AIConnectionFormModal'
import { ResidencyPanel } from './ResidencyPanel'

/**
 * The AI connections a vhost saves once and its AI steps choose by name, and
 * the rule that says where the vhost may send data for AI. Every signed-in
 * role reads them; an Editor changes connections, an administrator the rule.
 */
export function AIConnectionsPage() {
  const confirm = useConfirm()
  const queryClient = useQueryClient()
  const role = getSessionRole()
  const canEdit = canEditRole(role)
  const isAdmin = role === 'Administrator'
  const { selectedVHost, availableVHosts } = useVHost()
  const [chosen, setChosen] = useState<string | null>(null)
  const vhost = isSecretVHost(selectedVHost) ? selectedVHost : chosen
  const vhostOptions = useMemo(
    () => Array.from(new Set(['default', ...availableVHosts.filter((v) => isSecretVHost(v))])),
    [availableVHosts],
  )
  // undefined: closed. {} adds a connection; { entry } changes that one.
  const [editing, setEditing] = useState<{ entry?: AIConnectionEntry } | undefined>(undefined)

  const { data: report, isLoading, error } = useQuery({
    queryKey: aiConnectionsKey(vhost ?? ''),
    queryFn: ({ signal }) => getAIConnections(vhost as string, signal),
    enabled: !!vhost,
    retry: false,
  })
  const settle = (r: AIConnectionsReport) => queryClient.setQueryData(aiConnectionsKey(r.vhost), r)

  const remove = useMutation({
    mutationFn: (v: { vhost: string; name: string }) => deleteAIConnection(v.vhost, v.name),
    onSuccess: settle,
  })
  const test = useMutation({
    mutationFn: (v: { vhost: string; entry: AIConnectionEntry }) => testAIConnection(v.vhost, connectionOf(v.entry)),
  })
  const tested = test.variables?.vhost === vhost ? test.variables?.entry.name : undefined

  const askDelete = async (name: string) => {
    const ok = await confirm({
      title: 'Delete AI connection',
      message: `Delete ${name} from ${vhost}?`,
      consequence: 'No flow uses it. The secret that holds its key is kept.',
      confirmLabel: 'Delete connection',
      danger: true,
    })
    if (ok) remove.mutate({ vhost: vhost as string, name })
  }

  const rows = (report?.connections ?? []).map((c) => (
    <Table.Tr key={c.name}>
      <Table.Td fw={500}>{c.name}</Table.Td>
      <Table.Td>
        <Text size="sm">{providerLabel(c.provider)}</Text>
        {c.model && <Text size="xs" c="dimmed" style={{ overflowWrap: 'anywhere' }}>{c.model}</Text>}
      </Table.Td>
      <Table.Td>
        {c.allowed
          ? <Text size="sm">{placeLabel(c.place)}</Text>
          : <StatePill quiet tone="err">{placeLabel(c.place)}, not allowed</StatePill>}
      </Table.Td>
      <Table.Td>
        {c.used_by.length === 0 ? <Text size="sm" c="dimmed">No flows</Text> : (
          <Stack gap={2}>
            {c.used_by.slice(0, 3).map((w) => (
              <Text key={w.id} size="sm" c="var(--mantine-color-anchor)" component={Link} to="/workflows/$id" params={{ id: w.id } as never}>{w.name}</Text>
            ))}
            {c.used_by.length > 3 && (
              <Tooltip label={c.used_by.slice(3).map((w) => w.name).join(', ')} multiline maw={320}>
                <Text size="xs" c="dimmed">and {c.used_by.length - 3} more</Text>
              </Tooltip>
            )}
          </Stack>
        )}
      </Table.Td>
      {canEdit && (
        <Table.Td>
          <Group justify="flex-end" gap="xs" wrap="nowrap">
            <Tooltip label="Test">
              <ActionIcon variant="light" color="teal" radius="md" aria-label={`Test ${c.name}`}
                loading={test.isPending && tested === c.name} onClick={() => test.mutate({ vhost: vhost as string, entry: c })}>
                <IconPlugConnected size="1.1rem" stroke={1.5} />
              </ActionIcon>
            </Tooltip>
            <Tooltip label="Edit">
              <ActionIcon variant="light" color="blue" radius="md" aria-label={`Edit ${c.name}`} onClick={() => setEditing({ entry: c })}>
                <IconPencil size="1.1rem" stroke={1.5} />
              </ActionIcon>
            </Tooltip>
            <Tooltip label={c.used_by.length ? 'In use: choose another connection in its flows first' : 'Delete'}>
              <ActionIcon variant="light" color="red" radius="md" aria-label={`Delete ${c.name}`}
                data-disabled={c.used_by.length > 0 || undefined} aria-disabled={c.used_by.length > 0}
                onClick={() => { if (c.used_by.length === 0) void askDelete(c.name) }}>
                <IconTrash size="1.1rem" />
              </ActionIcon>
            </Tooltip>
          </Group>
        </Table.Td>
      )}
    </Table.Tr>
  ))

  return (
    <Box className="page-enter">
      <Stack gap="lg">
        <Box>
          <SectionHeader
            title="AI connections"
            meta={vhost && <Badge variant="light" size="lg" radius="sm" tt="none" aria-label="Virtual host shown">{vhost}</Badge>}
            lede="AI providers a virtual host sets up once, with their address, model and key. Its AI steps then choose one by name, so a new key or model is changed in one place."
            actions={vhost && report && canEdit && (
              <Button leftSection={<IconPlus size="1rem" />} onClick={() => setEditing({})}>Add connection</Button>
            )}
          />
          {!isSecretVHost(selectedVHost) && (
            <Select label="Virtual host" description="An AI connection belongs to one virtual host." placeholder="Select one"
              data={vhostOptions} value={chosen} onChange={setChosen} allowDeselect={false} maw={360} />
          )}
        </Box>

        {remove.error && (
          <Alert color="red" icon={<IconAlertCircle size="1rem" />} title="The connection was not deleted">
            {(remove.error as Error).message}
          </Alert>
        )}
        {tested && (test.data?.ok ? (
          <Alert color="green" icon={<IconPlugConnected size="1rem" />} title={`${tested} works`} withCloseButton onClose={test.reset}>
            {test.data.model} answered in {test.data.latency_ms.toLocaleString()} ms.
          </Alert>
        ) : (test.data || test.error) ? (
          <Alert color="red" icon={<IconAlertCircle size="1rem" />} title={`The test of ${tested} failed`} withCloseButton onClose={test.reset}>
            {test.data?.error ?? (test.error as Error).message}
          </Alert>
        ) : null)}

        {!vhost ? (
          <Paper radius="md" withBorder>
            <EmptyState compact icon={<IconSparkles size="1.3rem" />} title="Choose a virtual host"
              description="AI connections are kept per virtual host. Pick one above to see and change its own." />
          </Paper>
        ) : isLoading ? (
          <Group justify="center" p="xl"><Loader size="sm" /><Text size="sm" c="dimmed">Loading AI connections…</Text></Group>
        ) : error ? (
          <Alert color="red" icon={<IconAlertCircle size="1rem" />} title={`The AI connections of ${vhost} could not be loaded`}>
            {(error as Error).message}
          </Alert>
        ) : report ? (
          <>
            <Paper radius="md" withBorder style={{ overflow: 'hidden' }}>
              {rows.length === 0 ? (
                <EmptyState compact icon={<IconSparkles size="1.3rem" />} title={`No AI connections in ${vhost} yet`}
                  description="Add one, then choose it in the AI steps of this virtual host. A step can still set up a provider of its own."
                  action={canEdit ? { label: 'Add connection', onClick: () => setEditing({}) } : undefined} />
              ) : (
                <Table.ScrollContainer minWidth={700}>
                  <Table verticalSpacing="sm" horizontalSpacing="lg">
                    <Table.Thead>
                      <Table.Tr>
                        <Table.Th>Name</Table.Th>
                        <Table.Th>Provider</Table.Th>
                        <Table.Th>Handles data in</Table.Th>
                        <Table.Th>Used by</Table.Th>
                        {canEdit && <Table.Th style={{ textAlign: 'right' }}>Actions</Table.Th>}
                      </Table.Tr>
                    </Table.Thead>
                    <Table.Tbody>{rows}</Table.Tbody>
                  </Table>
                </Table.ScrollContainer>
              )}
            </Paper>
            <ResidencyPanel key={`${vhost}/${JSON.stringify(report.residency)}`} report={report} readOnly={!isAdmin} onSaved={settle} />
          </>
        ) : null}
      </Stack>

      {editing && vhost && report && (
        <AIConnectionFormModal vhost={vhost} connection={editing.entry && connectionOf(editing.entry)}
          taken={report.connections.map((c) => c.name)} isAdmin={isAdmin} onSaved={settle} onClose={() => setEditing(undefined)} />
      )}
    </Box>
  )
}
