import { useState } from 'react';
import { ActionIcon, Box, Button, Group, List, Menu, Modal, Pagination, Paper, Select, Stack, Table, Text, ThemeIcon, VisuallyHidden } from '@mantine/core';
import { useDebouncedValue } from '@mantine/hooks';
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { IconAlertCircle, IconDots, IconEdit, IconFolder, IconTrash } from '@tabler/icons-react';
import { apiFetch } from '@/api';
import { getSessionRole } from '@/auth/session';
import { canEditRole } from '@/auth/roles';
import { useVHost } from '@/context/VHostContext';
import { useLiveStatuses } from '@/hooks/useLiveStatuses';
import { LiveStatusIndicator } from '@/components/common/LiveStatusIndicator';
import { useWorkspaceFilterOptions, useWorkspaces } from '@/components/common/WorkspaceSelect';
import { EmptyState, FilterBar, StatePill } from '@/components/rows';
import { LinkRow, TableCard } from '@/components/table/TableCard';
import { ConnectionLogo } from './ConnectionLogo';
import { typeLook } from './connectionTypes';
import type { Sink, Source, Worker, Workflow } from '@/types';
import { cdcBadge, cdcWatchList, entryFor } from '@/lib/cdcWatch';
import { connectionUsage } from '@/lib/vhostMove';
import { connectionAddress, connectionState, liveStatusFor, type ConnectionKind } from './connectionModel';

const PAGE_SIZE = 30;

const WORDS: Record<ConnectionKind, { plural: string; Plural: string; newTo: string; editTo: string; param: string; lede: string }> = {
  source: {
    plural: 'sources', Plural: 'Sources', newTo: '/sources/new', editTo: '/sources/$sourceId/edit', param: 'sourceId',
    lede: 'A source is where data comes from: a database whose changes Hermod captures, a queue, an API.',
  },
  sink: {
    plural: 'sinks', Plural: 'Sinks', newTo: '/sinks/new', editTo: '/sinks/$sinkId/edit', param: 'sinkId',
    lede: 'A sink is where data goes: a warehouse, a queue, a webhook, a file.',
  },
};

/** "3 flows", "1 flow", "Not used", "2 flows · 1 in another vhost": the Used by column. */
export function usedBy(count: number, otherVHosts = 0): string {
  if (count === 0) return 'Not used';
  const base = `${count} ${count === 1 ? 'flow' : 'flows'}`;
  if (otherVHosts === 0) return base;
  return `${base} · ${otherVHosts} in ${otherVHosts === 1 ? 'another vhost' : 'other vhosts'}`;
}

type Connection = (Source | Sink) & { worker_id?: string; workspace_id?: string; status?: string; active?: boolean };

/**
 * Sources and sinks as one table: a row per connection with its name and its
 * type's mark, its type, where it is, the flows that use it, its live state
 * and ⋯ (Edit, Delete). The two pages differ only in the endpoint and the
 * words, which live in WORDS above.
 */
export function ConnectionsList({ kind }: { kind: ConnectionKind }) {
  const words = WORDS[kind];
  const queryClient = useQueryClient();
  const { selectedVHost } = useVHost();
  const canEdit = canEditRole(getSessionRole());
  const [search, setSearch] = useState('');
  const [debouncedSearch] = useDebouncedValue(search, 300);
  const [page, setPage] = useState(1);
  const [workspace, setWorkspace] = useState('all');
  const [toDelete, setToDelete] = useState<Connection | null>(null);
  const workspaces = useWorkspaces();
  const workspaceOptions = useWorkspaceFilterOptions();
  const { statuses: liveStatuses, connected } = useLiveStatuses();

  const { data: response, isLoading } = useQuery({
    queryKey: [words.plural, page, debouncedSearch, selectedVHost, workspace],
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const vhostParam = selectedVHost !== 'all' ? `&vhost=${selectedVHost}` : '';
      const wsParam = workspace !== 'all' ? `&workspace_id=${workspace}` : '';
      const res = await apiFetch(`/api/${words.plural}?page=${page}&limit=${PAGE_SIZE}&search=${encodeURIComponent(debouncedSearch)}${vhostParam}${wsParam}`);
      if (!res.ok) throw new Error(`Failed to fetch ${words.plural}`);
      return res.json() as Promise<{ data: Connection[]; total: number }>;
    },
    staleTime: 30_000,
    refetchInterval: false,
  });
  // What the change capture watch found on each source's database.
  const { data: cdc } = useQuery({ queryKey: ['cdc-watch'], queryFn: cdcWatchList, enabled: kind === 'source', staleTime: 60_000 });
  const items = response?.data || [];
  const total = response?.total || 0;
  const totalPages = Math.ceil(total / PAGE_SIZE);

  const { data: workersResponse } = useQuery({
    queryKey: ['workers-lite'],
    queryFn: async () => {
      const res = await apiFetch('/api/workers?limit=200');
      return res.ok ? res.json() : { data: [], total: 0 };
    },
    staleTime: 60_000,
    refetchInterval: false,
  });
  const workers: Worker[] = (workersResponse as { data: Worker[] })?.data || [];
  const workerName = (id?: string) => (id ? workers.find((w) => w.id === id)?.name || id : null);
  const workspaceName = (id?: string) => (id ? workspaces.find((w) => w.id === id)?.name || id : null);

  // The flows that use each connection: a row says how many, and a delete
  // names the running ones it would stop.
  const { data: workflowsResponse } = useQuery({
    queryKey: ['workflows-for-delete', selectedVHost],
    queryFn: async () => {
      const vhostParam = selectedVHost && selectedVHost !== 'all' ? `&vhost=${selectedVHost}` : '';
      const res = await apiFetch(`/api/workflows?limit=200${vhostParam}`);
      return res.ok ? res.json() : { data: [], total: 0 };
    },
    staleTime: 60_000,
    refetchInterval: false,
  });
  const workflows: Workflow[] = (workflowsResponse as { data: Workflow[] })?.data || [];
  const usersOf = (id: string) => workflows.filter((wf) => wf.nodes?.some((n: any) => n.type === kind && n.ref_id === id));
  const runningUsers = toDelete ? usersOf(toDelete.id).filter((wf) => wf.active) : [];

  // Who uses each connection in every vhost, not only the one shown: a flow
  // moved to another vhost may still use a connection that stayed here.
  const { data: usage } = useQuery({
    queryKey: ['connection-usage', selectedVHost],
    queryFn: () => connectionUsage(selectedVHost),
    staleTime: 60_000,
    retry: false,
  });
  const counts = kind === 'source' ? usage?.sources : usage?.sinks;
  const countOf = (id: string) => counts?.[id] ?? { total: usersOf(id).length, other_vhosts: 0 };
  const foreign = (usage?.foreign ?? []).filter((f) => f.kind === kind);
  const elsewhere = toDelete ? countOf(toDelete.id).other_vhosts : 0;

  const remove = useMutation({
    mutationFn: async (id: string) => {
      await apiFetch(`/api/${words.plural}/${id}`, { method: 'DELETE' });
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: [words.plural] }),
  });

  return (
    <Stack gap={0}>
      <FilterBar search={{ value: search, onChange: (v) => { setSearch(v); setPage(1); }, placeholder: `Search ${words.plural}` }}>
        <Select
          aria-label="Filter by workspace"
          data={workspaceOptions}
          value={workspace}
          onChange={(v) => { setWorkspace(v || 'all'); setPage(1); }}
          leftSection={<IconFolder size="1rem" stroke={1.5} />}
          allowDeselect={false}
          w={200}
        />
        <LiveStatusIndicator connected={connected} />
      </FilterBar>

      {!isLoading && items.length === 0 ? (
        <Paper withBorder radius={12}>
          <EmptyState
            title={search || workspace !== 'all' ? `No ${words.plural} match` : `No ${words.plural} yet`}
            detail={search || workspace !== 'all' ? 'Try another name or workspace.' : words.lede}
            action={canEdit && !search && workspace === 'all' ? { label: `Add ${kind}`, to: words.newTo } : undefined}
          />
        </Paper>
      ) : (
        <TableCard
          label={words.Plural}
          minWidth={820}
          head={(
            <Table.Tr>
              {/* Name and address share what the fixed columns leave, the name
                  the larger part. Both cells are max-width: 0 so neither takes
                  the other's share; with only the name held, a long address
                  kept its width and the name was cut to "SQL - Mulford Le…". */}
              <Table.Th w="42%">Name</Table.Th>
              <Table.Th w={130}>Type</Table.Th>
              <Table.Th w="26%">Address</Table.Th>
              <Table.Th w={100}>Used by</Table.Th>
              <Table.Th w={130}>Status</Table.Th>
              <Table.Th w={44}><VisuallyHidden>More</VisuallyHidden></Table.Th>
            </Table.Tr>
          )}
        >
          {items.map((item) => {
            const live = liveStatusFor(liveStatuses, kind, item.id);
            const state = connectionState(item, live);
            const cdcState = kind === 'source' ? cdcBadge(entryFor(cdc, item.id)) : null;
            const sub = [selectedVHost === 'all' ? item.vhost || 'default' : null, workerName(item.worker_id), workspaceName(item.workspace_id)].filter(Boolean).join(' · ');
            const use = countOf(item.id);
            const cells = (
              <>
                <Table.Td style={{ maxWidth: 0 }}>
                  <Group gap={10} wrap="nowrap">
                    <ConnectionLogo type={item.type} />
                    <Box style={{ minWidth: 0 }}>
                      {canEdit ? (
                        <Text component={Link} to={words.editTo} params={{ [words.param]: item.id } as never} className="hermod-name" truncate="end" display="block" title={item.name}>{item.name}</Text>
                      ) : (
                        <Text className="hermod-name" truncate="end" title={item.name}>{item.name}</Text>
                      )}
                      {sub && <Text className="hermod-sub" truncate="end">{sub}</Text>}
                    </Box>
                  </Group>
                </Table.Td>
                <Table.Td className="hermod-sub">{typeLook(item.type).label}</Table.Td>
                <Table.Td className="hermod-mono hermod-sub" style={{ maxWidth: 0 }}><Text inherit truncate="end">{connectionAddress(item)}</Text></Table.Td>
                <Table.Td className="hermod-sub">{usedBy(use.total, use.other_vhosts)}</Table.Td>
                <Table.Td>
                  <StatePill tone={state.tone} quiet>{state.label}</StatePill>
                  {cdcState && <Text className="hermod-sub" c={cdcState.tone === 'err' ? 'red.6' : cdcState.tone === 'warn' ? 'orange.6' : undefined}>{cdcState.label}</Text>}
                </Table.Td>
                <Table.Td>
                  {canEdit && (
                    <Menu position="bottom-end" withArrow shadow="md">
                      <Menu.Target>
                        <ActionIcon aria-label={`More for ${item.name}`} variant="subtle" color="gray"><IconDots size="1rem" /></ActionIcon>
                      </Menu.Target>
                      <Menu.Dropdown>
                        <Menu.Item component={Link} to={words.editTo} params={{ [words.param]: item.id } as any} leftSection={<IconEdit size="1rem" />}>Edit</Menu.Item>
                        <Menu.Item color="red" leftSection={<IconTrash size="1rem" />} onClick={() => setToDelete(item)}>Delete</Menu.Item>
                      </Menu.Dropdown>
                    </Menu>
                  )}
                </Table.Td>
              </>
            );
            return canEdit
              ? <LinkRow key={item.id} to={words.editTo} params={{ [words.param]: item.id }}>{cells}</LinkRow>
              : <Table.Tr key={item.id}>{cells}</Table.Tr>;
          })}
        </TableCard>
      )}

      {foreign.length > 0 && (
        <Stack gap="xs" mt="lg">
          <div className="hermod-section" style={{ margin: 0 }}><h2>From other vhosts</h2></div>
          <Text size="xs" c="dimmed">Flows here use these {words.plural}, which live in another vhost and are shared with it.</Text>
          <TableCard
            label={`${words.Plural} from other vhosts`}
            minWidth={640}
            head={(
              <Table.Tr>
                <Table.Th w="34%">Name</Table.Th>
                <Table.Th>Type</Table.Th>
                <Table.Th>Lives in</Table.Th>
                <Table.Th>Used by</Table.Th>
              </Table.Tr>
            )}
          >
            {foreign.map((f) => {
              const cells = (
                <>
                  <Table.Td style={{ maxWidth: 0 }}>
                    <Group gap={10} wrap="nowrap">
                      <ConnectionLogo type={f.type ?? ''} />
                      <Text className="hermod-name" truncate="end">{f.name || `A ${kind} in ${f.vhost}`}</Text>
                    </Group>
                  </Table.Td>
                  <Table.Td className="hermod-sub">{f.type ? typeLook(f.type).label : '—'}</Table.Td>
                  <Table.Td><StatePill tone="warn" quiet>From {f.vhost}</StatePill></Table.Td>
                  <Table.Td className="hermod-sub">{`${f.used_here} ${f.used_here === 1 ? 'flow' : 'flows'} here`}</Table.Td>
                </>
              );
              return canEdit && f.name
                ? <LinkRow key={f.id} to={words.editTo} params={{ [words.param]: f.id }}>{cells}</LinkRow>
                : <Table.Tr key={f.id}>{cells}</Table.Tr>;
            })}
          </TableCard>
        </Stack>
      )}

      {totalPages > 1 && (
        <Group justify="center" mt="md">
          <Pagination total={totalPages} value={page} onChange={setPage} />
        </Group>
      )}

      <Modal opened={!!toDelete} onClose={() => setToDelete(null)} title={<Text fw={700}>Delete {kind}</Text>} centered>
        <Stack gap="md">
          <Text size="sm">
            Delete <b>{toDelete?.name}</b>? This cannot be undone.
          </Text>
          {runningUsers.length > 0 && (
            <Paper withBorder p="sm" bg="var(--mantine-color-red-light)">
              <Group gap="xs" mb="xs">
                <IconAlertCircle size="1.1rem" color="var(--mantine-color-red-6)" />
                <Text size="sm" fw={600}>These running flows use it and will be turned off</Text>
              </Group>
              <List size="sm" spacing={4} icon={<ThemeIcon color="red" size={16} radius="xl"><IconAlertCircle size="0.8rem" /></ThemeIcon>}>
                {runningUsers.map((wf) => <List.Item key={wf.id}>{wf.name}</List.Item>)}
              </List>
            </Paper>
          )}
          {elsewhere > 0 && (
            <Paper withBorder p="sm" bg="var(--mantine-color-orange-light)">
              <Group gap="xs" wrap="nowrap" align="flex-start">
                <IconAlertCircle size="1.1rem" color="var(--mantine-color-orange-6)" style={{ flex: 'none' }} />
                <Text size="sm">
                  {elsewhere === 1 ? 'A flow in another vhost also uses it.' : `${elsewhere} flows in other vhosts also use it.`} They would stop working too.
                </Text>
              </Group>
            </Paper>
          )}
          <Group justify="flex-end">
            <Button variant="default" onClick={() => setToDelete(null)}>Cancel</Button>
            <Button color="red" onClick={() => { if (toDelete) { remove.mutate(toDelete.id); setToDelete(null); } }}>
              Delete {kind}
            </Button>
          </Group>
        </Stack>
      </Modal>
    </Stack>
  );
}
