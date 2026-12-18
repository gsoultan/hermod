import { homeWorkflowsQuery } from '@/lib/pageQueries';
import { PanelBoundary } from '@/components/common/PanelBoundary';
import { useState } from 'react';
import { useNow } from '@/hooks/useNow';
import { Box, Button, Group, Paper, Stack, Text, UnstyledButton } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { Link } from '@tanstack/react-router';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { IconAlertTriangle, IconChevronRight, IconCircleCheck, IconDatabase, IconGitBranch, IconInbox, IconPlug, IconPlus, IconSitemap } from '@tabler/icons-react';
import { apiFetch } from '@/api';
import { getSessionRole, getSessionUser } from '@/auth/session';
import { useVHost } from '@/context/VHostContext';
import { useDashboardStream } from '@/hooks/useDashboardStream';
import type { Workflow } from '@/types';
import { PageHeader, Row, RowList } from '@/components/rows';
import { FlowsTable } from '@/components/flows/FlowsTable';
import { useFlowActivity } from '@/components/flows/useFlowActivity';
import { DataLineageModal } from '@/components/modals/DataLineageModal';
import { useWaitingApprovals } from '@/lib/approvals';
import { cdcAttention, cdcWatchList, inVHost } from '@/lib/cdcWatch';
import { attentionItems, greeting, isFirstRun, statusLine, topProblems, type AttentionItem } from './homeModel';
import { useWorkflowErrors, type WorkflowError } from '@/lib/workflowErrors';
import { PlatformPanel } from './PlatformPanel';
import { homePoll, useHomeLiveRefresh } from './liveRefresh';
import { AtAGlance } from './AtAGlance';

const FLOWS_ON_HOME = 4;

interface HomePageProps {
  /** The clock, injectable so the greeting can be tested. */
  now?: Date;
}

/**
 * Home: a greeting, one line on how the platform is doing, what needs you,
 * your flows, and the platform metrics underneath. On an empty install it
 * becomes the three steps to a first flow instead.
 */
export function HomePage({ now: nowProp }: HomePageProps) {
  // A ticking clock rather than new Date() in render, which a memoizing
  // compiler would freeze at the first render.
  const tick = useNow(true, 30_000);
  const now = nowProp ?? new Date(tick);
  const user = getSessionUser();
  const role = getSessionRole();
  const canEdit = role === 'Administrator' || role === 'Editor';
  const { selectedVHost } = useVHost();
  const { stats, series, error, connection } = useDashboardStream(selectedVHost);
  // A frame that says a flow or an error changed refetches that list now; the
  // timers below are a safety net, slow while the socket is live.
  useHomeLiveRefresh(selectedVHost, stats);
  const mps = series.length > 0 ? series[series.length - 1] : stats.throughput;

  const vh = encodeURIComponent(selectedVHost);
  // Shared with the route, which prefetches it when a link here is hovered.
  const { data: workflowsData, isLoading: flowsLoading } = useQuery({
    ...homeWorkflowsQuery(selectedVHost),
    refetchInterval: homePoll(connection, 30_000),
  });
  const waiting = useWaitingApprovals();
  const { data: deadLetters } = useQuery({
    queryKey: ['dead-letters', 'stats', selectedVHost],
    queryFn: async () => {
      const res = await apiFetch(`/api/dead-letters/stats?vhost=${vh}`, { silent: true });
      return (await res.json()) as { queued?: number; last_24h?: number };
    },
    refetchInterval: homePoll(connection, 60_000),
  });

  // What the change capture watch found on the source databases. The server
  // leaves out what the caller may not see; the picker narrows it further.
  const { data: cdc } = useQuery({ queryKey: ['cdc-watch'], queryFn: cdcWatchList, refetchInterval: 60_000 });

  const { data: errorsData } = useWorkflowErrors(selectedVHost, 'open');
  // Errors age by the real clock; `now` is only the greeting's.
  const clock = new Date(tick);
  const errors = errorsData?.data ?? [];

  const workflows = workflowsData?.data ?? [];
  const total = workflowsData?.total ?? workflows.length;
  // A database filling its disk takes every flow on it down, so it leads.
  const items = [
    ...cdcAttention(inVHost(cdc, selectedVHost)),
    ...attentionItems({
      workflows,
      stats,
      deadLettersQueued: deadLetters?.queued ?? 0,
      waiting,
      errors,
      now: clock,
    }),
  ];
  const top = items.some((i) => i.key === 'errors') ? topProblems(errors, clock) : [];
  const firstRun = !flowsLoading && isFirstRun(stats, workflows);
  const [lineageOpened, setLineageOpened] = useState(false);

  return (
    <Stack gap={0} maw={1120} mx="auto" w="100%">
      <PageHeader
        title={greeting(now, user?.username)}
        lede={statusLine(stats, mps)}
        actions={!firstRun && (
          <>
            <Button variant="default" leftSection={<IconSitemap size="1rem" />} onClick={() => setLineageOpened(true)}>
              Lineage
            </Button>
            {canEdit && (
              <Button component={Link} to="/workflows/new" leftSection={<IconPlus size="1rem" />}>
                New flow
              </Button>
            )}
          </>
        )}
      />

      {firstRun ? (
        <GetStarted canEdit={canEdit} />
      ) : (
        <>
          <Box mt="lg">
            <PanelBoundary name="At a glance">
              <AtAGlance vhost={selectedVHost} stats={stats} mps={mps} workflows={workflows} deadLetters={deadLetters} />
            </PanelBoundary>
          </Box>

          <Section title="Needs you" aside={items.length > 0 && `${items.length} ${items.length === 1 ? 'item' : 'items'}`}>
            {items.length === 0 ? (
              <Paper withBorder radius={10} px="md" py="sm">
                <Group gap="xs">
                  <IconCircleCheck size="1.1rem" color="var(--mantine-color-green-6)" aria-hidden />
                  <Text size="sm">Everything is running normally</Text>
                </Group>
              </Paper>
            ) : (
              <PanelBoundary name="Needs you"><NeedsYou items={items} /></PanelBoundary>
            )}
            {top.length > 0 && <PanelBoundary name="Top problems"><TopProblems problems={top} /></PanelBoundary>}
          </Section>

          <PanelBoundary name="Flows">
            <HomeFlows flows={workflows} total={total} loading={flowsLoading} />
          </PanelBoundary>
        </>
      )}

      <Box mt="xl">
        <PanelBoundary name="Platform">
          <PlatformPanel stats={stats} series={series} error={error} connection={connection} />
        </PanelBoundary>
      </Box>
      <PanelBoundary name="Lineage">
        <DataLineageModal opened={lineageOpened} onClose={() => setLineageOpened(false)} />
      </PanelBoundary>
    </Stack>
  );
}

/** What needs someone: an icon by how bad it is, what and why, one button. */
function NeedsYou({ items }: { items: AttentionItem[] }) {
  return (
    <Paper withBorder radius={10} style={{ overflow: 'hidden' }}>
      <Box component="ul" aria-label="Needs you" m={0} p={0} style={{ listStyle: 'none' }}>
        {items.map((item) => {
          const Icon = item.tone === 'info' ? IconInbox : IconAlertTriangle;
          return (
            <Box component="li" key={item.key} className="hermod-attention">
              <span className="hermod-attention-icon" data-tone={item.tone === 'err' ? 'err' : 'warn'}>
                <Icon size={16} aria-hidden />
              </span>
              <Box style={{ minWidth: 0 }}>
                <Text className="hermod-attention-title">{item.title}</Text>
                {item.detail && <Text className="hermod-attention-detail">{item.detail}</Text>}
              </Box>
              <Button component={Link} to={item.action.to} params={item.action.params as never} search={item.action.search as never} size="xs" variant="default">
                {item.action.label}
              </Button>
            </Box>
          );
        })}
      </Box>
    </Paper>
  );
}

/** The first three problems of Activity › Errors, each opening that problem there. */
function TopProblems({ problems }: { problems: WorkflowError[] }) {
  return (
    <Paper withBorder radius={10} mt="sm" style={{ overflow: 'hidden' }}>
      <Text size="xs" c="dimmed" fw={600} px="md" pt="sm" pb={4}>Top problems</Text>
      <Box component="ul" aria-label="Top problems" m={0} p={0} style={{ listStyle: 'none' }}>
        {problems.map((e) => (
          <Box component="li" key={e.id} style={{ borderTop: '1px solid var(--mantine-color-default-border)' }}>
            <UnstyledButton component={Link} to="/activity" search={{ tab: 'errors', error: e.id } as never} display="block" px="md" py="xs">
              <Group gap="sm" wrap="nowrap" justify="space-between">
                <Box style={{ minWidth: 0 }}>
                  <Text size="sm" fw={600} truncate="end">{e.headline}</Text>
                  <Text size="xs" c="dimmed" truncate="end">
                    {e.workflow_name || e.workflow_id}{e.step_name ? ` › ${e.step_name}` : ''}
                  </Text>
                </Box>
                {e.kind === 'messages' && (
                  <Text size="xs" c="red.7" fw={600} style={{ flex: 'none' }}>
                    {e.count.toLocaleString('en-US')} failed
                  </Text>
                )}
              </Group>
            </UnstyledButton>
          </Box>
        ))}
      </Box>
    </Paper>
  );
}

function Section({ title, aside, children }: { title: string; aside?: React.ReactNode; children: React.ReactNode }) {
  return (
    <section>
      <div className="hermod-section">
        <h2>{title}</h2>
        {aside && <span className="hermod-section-aside">{aside}</span>}
      </div>
      {children}
    </section>
  );
}

/** The first few flows, as the table Flows shows them all in. */
function HomeFlows({ flows, total, loading }: { flows: Workflow[]; total: number; loading: boolean }) {
  const shown = flows.slice(0, FLOWS_ON_HOME);
  const { rates, lastEvent } = useFlowActivity(flows);
  return (
    <Section
      title="Flows"
      aside={total > 0 && (
        <Link to="/workflows" aria-label={`View all ${total} ${total === 1 ? 'flow' : 'flows'}`}>
          View all <IconChevronRight size={14} aria-hidden />
        </Link>
      )}
    >
      {loading ? (
        <Text size="sm" c="dimmed">Loading…</Text>
      ) : shown.length === 0 ? (
        <Text size="sm" c="dimmed">No flows in this virtual host yet.</Text>
      ) : (
        <FlowsTable flows={shown} rates={rates} lastEvent={lastEvent} />
      )}
    </Section>
  );
}

/** The empty install: three steps, in order, plus a sample to skip them. */
function GetStarted({ canEdit }: { canEdit: boolean }) {
  const queryClient = useQueryClient();
  const [loading, setLoading] = useState(false);

  // The sample scenario was the dashboard's "Bootstrap Enterprise Scenario";
  // same endpoint, a name that says what it does.
  const loadSample = async () => {
    setLoading(true);
    try {
      const res = await apiFetch('/api/infra/bootstrap-scenario', { method: 'POST' });
      if (!res.ok) throw new Error('The sample could not be loaded');
      const data = await res.json().catch(() => ({}));
      notifications.show({ title: 'Sample loaded', message: data.message ?? 'Sources, sinks and flows were created.', color: 'green' });
      queryClient.invalidateQueries({ queryKey: ['workflows'] });
    } catch (err) {
      notifications.show({ title: 'Sample not loaded', message: err instanceof Error ? err.message : 'Unknown error', color: 'red' });
    } finally {
      setLoading(false);
    }
  };

  return (
    <Section
      title="Get started"
      aside={canEdit && (
        <Button variant="light" size="xs" onClick={loadSample} loading={loading}>
          Load a sample
        </Button>
      )}
    >
      <RowList aria-label="Get started">
        <Row icon={IconDatabase} title="1. Connect a source" detail="Where the data comes from: a database, a queue, an API." to="/sources/new" />
        <Row icon={IconPlug} title="2. Connect a sink" detail="Where it goes: a warehouse, a topic, a webhook." to="/sinks/new" />
        <Row icon={IconGitBranch} title="3. Make your first flow" detail="Source, the steps in between, sink. Switch it on." to="/workflows/new" />
      </RowList>
      {!canEdit && (
        <Text size="sm" c="dimmed">An editor or administrator sets these up. You can watch them run from here.</Text>
      )}
    </Section>
  );
}
