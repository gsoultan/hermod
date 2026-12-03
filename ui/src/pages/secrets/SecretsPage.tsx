import { useMemo, useState } from 'react'
import {
  ActionIcon, Alert, Badge, Box, Button, Code, CopyButton, Group, Loader, Paper, Select, Stack, Table, Text,
  Tooltip,
} from '@mantine/core'
import { IconAlertCircle, IconCheck, IconCopy, IconKey, IconPlus, IconRefresh, IconSearch, IconTrash } from '@tabler/icons-react'
import { useMutation, useQueries, useQueryClient } from '@tanstack/react-query'
import { useVHost } from '@/context/VHostContext'
import { useConfirm } from '@/components/common/ConfirmProvider'
import { EmptyState } from '@/components/common/EmptyState'
import {
  deleteVHostSecret, isSecretVHost, listVHostSecrets, vhostSecretsKey, type VHostSecretEntry,
} from '@/lib/vhostSecrets'
import { SecretFormModal } from './SecretFormModal'
import { FilterBar, SectionHeader } from '@/components/rows';

/** A timestamp as the table shows it; storage's zero time means "not recorded". */
function when(iso: string | undefined): string {
  if (!iso || iso.startsWith('0001-')) return '—'
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '—' : d.toLocaleString()
}

/**
 * The secrets a vhost holds for its own workflows.
 *
 * Names only: the API never returns a value, so there is nothing here to
 * reveal. A secret is used by writing {{secret.NAME}} in a workflow of the same
 * vhost; a name the vhost does not hold falls back to the global secret manager.
 */
export function SecretsPage() {
  const confirm = useConfirm()
  const queryClient = useQueryClient()
  const { selectedVHost, availableVHosts } = useVHost()

  // "All vhosts" is a filter, not a place a secret can live, so the page asks.
  const [chosen, setChosen] = useState<string | null>(null)
  const vhost = isSecretVHost(selectedVHost) ? selectedVHost : chosen
  const vhostOptions = useMemo(
    () => Array.from(new Set(['default', ...availableVHosts.filter((v) => isSecretVHost(v))])),
    [availableVHosts],
  )

  // undefined: closed. { vhost, name } rotates that secret; { vhost } adds one.
  const [editing, setEditing] = useState<{ vhost: string; name?: string } | undefined>(undefined)

  // With no vhost picked, every vhost's secrets are listed together, so a
  // secret can be found before knowing where it lives.
  const scope = vhost ? [vhost] : vhostOptions
  const lists = useQueries({
    queries: scope.map((v) => ({
      queryKey: vhostSecretsKey(v),
      queryFn: ({ signal }: { signal: AbortSignal }) => listVHostSecrets(v, signal),
      retry: false,
    })),
  })
  const isLoading = lists.some((l) => l.isLoading)
  const failed = scope.flatMap((v, i) => (lists[i]?.error ? [{ vhost: v, error: lists[i].error as Error }] : []))
  const secrets: Array<VHostSecretEntry & { vhost: string }> =
    scope.flatMap((v, i) => (lists[i]?.data ?? []).map((s) => ({ ...s, vhost: v })))

  const deleteMutation = useMutation({
    mutationFn: ({ vhost: v, name }: { vhost: string; name: string }) => deleteVHostSecret(v, name),
    onSuccess: (_, { vhost: v }) => queryClient.invalidateQueries({ queryKey: vhostSecretsKey(v) }),
  })

  const askDelete = async (v: string, name: string) => {
    const ok = await confirm({
      title: 'Delete secret',
      message: `Delete ${name} from ${v}?`,
      consequence: `Workflows in ${v} that read it will get the global secret of that name, or nothing.`,
      confirmLabel: 'Delete secret',
      danger: true,
    })
    if (ok) deleteMutation.mutate({ vhost: v, name })
  }

  // Every secret of a vhost comes back in one response, so the search runs here.
  const [search, setSearch] = useState('')
  const q = search.trim().toLowerCase()
  const shown = secrets.filter((s) => !q || s.name.toLowerCase().includes(q))

  const rows = shown.map((s) => {
    const usage = `{{secret.${s.name}}}`
    return (
      <Table.Tr key={`${s.vhost}/${s.name}`}>
        <Table.Td fw={500} ff="var(--mantine-font-family-monospace)">{s.name}</Table.Td>
        {!vhost && <Table.Td><Badge variant="light" radius="sm" tt="none">{s.vhost}</Badge></Table.Td>}
        <Table.Td>
          <Group gap={4} wrap="nowrap">
            <Code>{usage}</Code>
            <CopyButton value={usage}>
              {({ copied, copy }) => (
                <Tooltip label={copied ? 'Copied' : 'Copy'}>
                  <ActionIcon variant="subtle" color={copied ? 'teal' : 'gray'} size="sm" onClick={copy} aria-label={`Copy ${usage}`}>
                    {copied ? <IconCheck size="0.9rem" /> : <IconCopy size="0.9rem" />}
                  </ActionIcon>
                </Tooltip>
              )}
            </CopyButton>
          </Group>
        </Table.Td>
        <Table.Td>{when(s.updated_at)}</Table.Td>
        <Table.Td>{s.updated_by || '—'}</Table.Td>
        <Table.Td>
          <Group justify="flex-end" gap="xs" wrap="nowrap">
            <Tooltip label="Replace the value">
              <ActionIcon variant="light" color="blue" radius="md" aria-label={`Rotate ${s.name}`} onClick={() => setEditing({ vhost: s.vhost, name: s.name })}>
                <IconRefresh size="1.1rem" stroke={1.5} />
              </ActionIcon>
            </Tooltip>
            <Tooltip label="Delete">
              <ActionIcon variant="light" color="red" radius="md" aria-label={`Delete ${s.name}`} onClick={() => askDelete(s.vhost, s.name)}>
                <IconTrash size="1.1rem" />
              </ActionIcon>
            </Tooltip>
          </Group>
        </Table.Td>
      </Table.Tr>
    )
  })

  return (
    <Box className="page-enter">
      <Stack gap="lg">
        <Box>
          <SectionHeader
            title="Secrets"
            meta={vhost && <Badge variant="light" size="lg" radius="sm" tt="none" aria-label="Virtual host shown">{vhost}</Badge>}
            lede={<>API keys, passwords and tokens a virtual host keeps for its own flows. A value is encrypted, and is never shown again once saved. Use one as <Code>{'{{secret.NAME}}'}</Code> in any source, step or sink setting.</>}
            actions={vhost && (
              <Button leftSection={<IconPlus size="1rem" />} onClick={() => setEditing({ vhost })}>
                Add secret
              </Button>
            )}
          />
          {!isSecretVHost(selectedVHost) && (
            <Select
              label="Virtual host"
              description="A secret belongs to one virtual host. Pick one to add a secret."
              placeholder="All virtual hosts"
              data={vhostOptions}
              value={chosen}
              onChange={setChosen}
              clearable
              maw={360}
            />
          )}
        </Box>

        {deleteMutation.error && (
          <Alert color="red" icon={<IconAlertCircle size="1rem" />} title="The secret was not deleted">
            {(deleteMutation.error as Error).message}
          </Alert>
        )}

        <Box>
          <FilterBar search={{
            value: search,
            onChange: setSearch,
            placeholder: vhost ? 'Search secrets' : 'Search secrets in every virtual host',
          }} />
          {failed.length > 0 && failed.length < scope.length && (
            <Alert mb="md" color="red" icon={<IconAlertCircle size="1rem" />} title="Some virtual hosts could not be read">
              {failed.map((f) => `${f.vhost}: ${f.error.message}`).join(' · ')}
            </Alert>
          )}
          <Paper radius="md" withBorder style={{ overflow: 'hidden' }}>
            {isLoading ? (
              <Group justify="center" p="xl"><Loader size="sm" /><Text size="sm" c="dimmed">Loading secrets…</Text></Group>
            ) : failed.length > 0 && failed.length === scope.length ? (
              <Alert m="md" color="red" icon={<IconAlertCircle size="1rem" />}
                title={vhost ? `The secrets of ${vhost} could not be loaded` : 'The secrets could not be loaded'}>
                {failed[0].error.message}
              </Alert>
            ) : rows.length === 0 && q ? (
              <EmptyState compact icon={<IconSearch size="1.3rem" />} title={`No secrets match "${search.trim()}"`}
                description={vhost ? 'Try another part of the name.' : 'Try another part of the name. Every virtual host was searched.'}
                action={{ label: 'Clear search', onClick: () => setSearch('') }} />
            ) : rows.length === 0 && !vhost ? (
              <EmptyState compact icon={<IconKey size="1.3rem" />} title="No secrets yet"
                description="Secrets are kept per virtual host. Pick one above to add the first." />
            ) : rows.length === 0 && vhost ? (
              <EmptyState compact icon={<IconKey size="1.3rem" />} title={`No secrets in ${vhost} yet`}
                description={<>Add one, then read it in a flow of this virtual host with <Code>{'{{secret.NAME}}'}</Code>. A name this virtual host does not hold is read from the global secret manager.</>}
                action={{ label: 'Add secret', onClick: () => setEditing({ vhost }) }} />
            ) : (
              <Table.ScrollContainer minWidth={700}>
                <Table verticalSpacing="sm" horizontalSpacing="lg">
                  <Table.Thead>
                    <Table.Tr>
                      <Table.Th>Name</Table.Th>
                      {!vhost && <Table.Th>Virtual host</Table.Th>}
                      <Table.Th>Use in a workflow</Table.Th>
                      <Table.Th>Last updated</Table.Th>
                      <Table.Th>By</Table.Th>
                      <Table.Th style={{ textAlign: 'right' }}>Actions</Table.Th>
                    </Table.Tr>
                  </Table.Thead>
                  <Table.Tbody>{rows}</Table.Tbody>
                </Table>
              </Table.ScrollContainer>
            )}
          </Paper>
        </Box>
      </Stack>

      {editing && (
        <SecretFormModal vhost={editing.vhost} name={editing.name} onClose={() => setEditing(undefined)} />
      )}
    </Box>
  )
}
