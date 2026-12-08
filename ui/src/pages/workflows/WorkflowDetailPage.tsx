import { useState, useMemo, useEffect, useCallback, useRef, lazy, Suspense } from 'react';
import { ChangesMissingCard } from '@/components/flows/ChangesMissingCard';
import { PausedOnFailureCard } from '@/components/flows/PausedOnFailureCard';
import { 
  ReactFlowProvider,
  useNodesState,
  useEdgesState,
  type Node,
  type Edge
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import { 
  Title, Button, Group, Paper, Stack, Text, Box, Divider, Badge, ScrollArea, Flex,
  Table, ActionIcon, Tooltip, Pagination, TextInput, Tabs, Modal, Code, Menu,
  useMantineColorScheme, Loader, UnstyledButton, Alert
} from '@mantine/core';
import { Link, useNavigate, useParams, useSearch } from '@tanstack/react-router';
import { useQuery, useQueryClient, useMutation } from '@tanstack/react-query';
import { apiFetch } from '@/api';
import { useDisclosure, useDebouncedValue, useMediaQuery } from '@mantine/hooks';
import { formatDateTime } from '@/utils/dateUtils';
import { JourneyStep, type TraceStep } from './traces/JourneyStep';
import { traceOutcome, type SinkNode } from './traces/traceOutcome';
import { TraceListStatus, TraceOutcomeBanner } from './traces/TraceOutcome';
import { 
  IconArrowLeft, IconRotateDot, IconChevronRight, IconClock, IconCopy, IconDots, IconEye, IconHistory, IconInfoCircle, IconPencil, IconRefresh, IconSearch, IconTimeline,
  IconPlayerPlay, IconFirstAidKit, IconShieldLock, IconTrash, IconChevronDown, IconSettings, IconEraser, IconRoute,
  IconDownload
} from '@tabler/icons-react';
import { WorkflowDebugger } from './WorkflowDebugger';
import { StatePill } from '@/components/rows';
import { FLOW_ACTIONS_HEIGHT } from '@/components/layout/nav';
import { FlowHeader } from '@/components/flows/FlowHeader';
import { useConnectionNames } from '@/components/flows/useConnectionNames';
import { flowState } from '@/components/flows/FlowRow';
import { FLOW_TABS, flowTab, type FlowTab } from './flowTabs';
import { useFlowActions } from './useFlowActions';
import { ComplianceReportModal } from './ComplianceReportModal';
import { DetailFlowCanvas, toViewEdges } from './WorkflowEditor/components/DetailFlowCanvas';
import { SampleInspector } from './WorkflowEditor/components/SampleInspector';
import { useWorkflowWebSockets } from './WorkflowEditor/hooks/useWorkflowWebSockets';
import { noLiveState, toStoreValues } from './WorkflowEditor/hooks/useWorkflowInitialization';
import { useSimulation } from './WorkflowEditor/hooks/useSimulation';
import { SimulationInputModal } from './WorkflowEditor/simulation/SimulationInputModal';
import { useWorkflowStore } from './WorkflowEditor/store/useWorkflowStore';
import { useConfirm } from '@/components/common/ConfirmProvider';
import { useSessionStore } from '@/auth/session';
import { canEditRole, canOperateFlows } from '@/auth/roles';
import { ExecutionsPanel } from './executions/ExecutionsPanel';
import { TransactionRunsPanel } from './executions/TransactionRunsPanel';
import { RunWithInputModal } from './executions/RunWithInputModal';
import { ProposalsPanel } from './proposals/ProposalsPanel';
import { TuningMetrics } from './tuning/TuningMetrics';
import { Recommendations } from './tuning/Recommendations';
import { LookupPlans } from './tuning/LookupPlans';
import { DatabaseCards } from './tuning/DatabaseCards';
import { useInsights } from '@/lib/insights';
import { ReleaseDialog } from '../environments/ReleaseDialog';
import { useInstance } from '@/lib/environments';
import { DeployButton, usePromoteTarget } from '../environments/DeployButton';
import { useProposals } from '@/lib/proposals';
import { connectWithReconnect } from '@/lib/reconnectingSocket';
import { useFlowSchedule } from '@/lib/flowSchedule';
import { FillScrollArea } from '@/components/common/FillScrollArea';
// A step's settings pull in every node form, which the page does not need until a
// step is opened, so they load then.
const NodeDetailsModal = lazy(() =>
  import('./WorkflowEditor/components/NodeDetailsModal').then((m) => ({ default: m.NodeDetailsModal })),
);

const API_BASE = '/api';

export function WorkflowDetailPage() {
  const confirm = useConfirm();
  const { id } = useParams({ from: '/workflows/$id' }) as any;
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const urlSearch = useSearch({ strict: false }) as { tab?: string; run?: string } | undefined;
  const [activeTab, setActiveTab] = useState<FlowTab>(() => flowTab(urlSearch?.tab));
  // The tab is in the URL so a link can open a flow on Runs or Tuning, and Back comes back to the same tab.
  const openTab = useCallback((value: string | null) => {
    const tab = flowTab(value);
    setActiveTab(tab);
    navigate({ to: '/workflows/$id', params: { id }, search: { tab }, replace: true } as any);
  }, [id, navigate]);
  const [complianceOpened, setComplianceOpened] = useState(false);
  const [selectedTraceID, setSelectedTraceID] = useState<string | null>(null);
  // ?run= opens one run, as Activity › Errors links to the latest failed one.
  const [selectedRunID, setSelectedRunID] = useState<string | null>(() => urlSearch?.run || null);
  // Running, replaying and deciding are Editor actions; the server enforces
  // the same rule, this only keeps the buttons off a Viewer's screen.
  const role = useSessionStore((s) => s.user?.role);
  const canEdit = canEditRole(role);
  // An Operator may turn the flow on and off and replay its runs, and change
  // nothing in it.
  const canOperate = canOperateFlows(role);
  const [runInputOpened, setRunInputOpened] = useState(false);
  // The step whose settings are open, read only. Any role may look.
  const [openNodeId, setOpenNodeId] = useState<string | null>(null);
  const [promoteOpened, setPromoteOpened] = useState(false);
  const { data: environment } = useInstance();
  // Production is where workflows arrive, not where they leave from.
  const canPromote = canEdit && (environment?.role === 'development' || environment?.role === 'staging');
  const { data: proposals } = useProposals(id);
  const pendingProposals = (proposals ?? []).filter((p) => p.status === 'pending').length;
  const openRun = useCallback((runId: string) => {
    setSelectedRunID(runId);
    openTab('runs');
  }, [openTab]);
  // Paging by cursor rather than by offset. The server reads traces newest
  // first, so "the next page" is "older than the last row I saw" — one index
  // seek, whatever page you are on. An offset has to read and discard
  // everything ahead of it, which is what made deep pages slow. One entry per
  // page visited, so Previous is a pop rather than another query shape.
  const [traceCursors, setTraceCursors] = useState<string[]>([]);
  const traceCursor = traceCursors.length > 0 ? traceCursors[traceCursors.length - 1] : null;
  const TRACES_PER_PAGE = 50;

  const { data: traces, isLoading: isTracesLoading } = useQuery({
    queryKey: ['traces', id, traceCursor],
    queryFn: async () => {
      const params = new URLSearchParams({ limit: String(TRACES_PER_PAGE) });
      if (traceCursor) params.set('before', traceCursor);
      const res = await apiFetch(`/api/workflows/${id}/traces?${params.toString()}`);
      if (!res.ok) throw new Error('Failed to fetch traces');
      return res.json();
    },
    enabled: activeTab === 'traces',
  });

  // The advisor's recommendations, read only while the Tuning tab is open.
  const insights = useInsights(id, activeTab === 'tuning');

  const { data: versions, isLoading: isVersionsLoading } = useQuery({
    queryKey: ['versions', id],
    queryFn: async () => {
      const res = await apiFetch(`/api/workflows/${id}/versions`);
      if (!res.ok) throw new Error('Failed to fetch versions');
      return res.json();
    },
    enabled: activeTab === 'history',
  });

  const rollbackMutation = useMutation({
    mutationFn: async (version: number) => {
      const res = await apiFetch(`/api/workflows/${id}/rollback/${version}`, {
        method: 'POST'
      });
      if (!res.ok) throw new Error(await res.text());
      return res.json();
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['workflow', id] });
      queryClient.invalidateQueries({ queryKey: ['versions', id] });
      openTab('build');
    }
  });

  // Asked before the mutation, not inside it: a cancelled confirm returned from
  // the mutation with no value, which React Query counts as a success, so the
  // rollback was reported as done when nothing had been sent.
  const restoreVersion = async (version: number) => {
    if (!await confirm({ title: 'Roll back workflow', message: `Replace the current definition with version ${version}?`, consequence: 'The running definition is overwritten and unsaved edits are lost.', confirmLabel: 'Roll back', danger: true })) return;
    rollbackMutation.mutate(version);
  };

  const toggleMutation = useMutation({
    mutationFn: async () => {
       await apiFetch(`${API_BASE}/workflows/${id}/toggle`, {
         method: 'POST'
       });
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['workflow', id] });
    }
  });

  const { data: selectedTrace, isLoading: isTraceDetailLoading } = useQuery({
    queryKey: ['trace', id, selectedTraceID],
    queryFn: async () => {
      // Use query parameter for message_id to avoid issues with slashes in IDs (e.g. Postgres LSNs)
      const res = await apiFetch(`/api/workflows/${id}/traces/?message_id=${encodeURIComponent(selectedTraceID || '')}`);
      if (!res.ok) throw new Error('Failed to fetch trace detail');
      return res.json();
    },
    enabled: !!selectedTraceID,
  });
  const { colorScheme } = useMantineColorScheme();
  const isDark = colorScheme === 'dark';
  const phone = useMediaQuery('(max-width: 47.99em)');
  
  // Logs state
  const [search, setSearch] = useState('');
  const [debouncedSearch] = useDebouncedValue(search, 300);
  const [activePage, setPage] = useState(1);
  const itemsPerPage = 20;
  const [selectedLog, setSelectedLog] = useState<any>(null);
  const [opened, { open, close }] = useDisclosure(false);
  const [realtimeLogs, setRealtimeLogs] = useState<any[]>([]);
  const [engineStatus, setEngineStatus] = useState<any>(null);

  const [nodes, setNodesRaw, onNodesChange] = useNodesState<Node>([]);
  const [edges, setEdgesRaw, onEdgesChange] = useEdgesState<Edge>([]);

  const setNodes = useCallback((nds: any) => {
    setNodesRaw((current: Node[]) => {
      const next = typeof nds === 'function' ? nds(current) : nds;
      if (JSON.stringify(next) === JSON.stringify(current)) return current;
      return next;
    });
  }, [setNodesRaw]);

  const setEdges = useCallback((eds: any) => {
    setEdgesRaw((current: Edge[]) => {
      const next = typeof eds === 'function' ? eds(current) : eds;
      if (JSON.stringify(next) === JSON.stringify(current)) return current;
      return next;
    });
  }, [setEdgesRaw]);


  const { data: workflow, isLoading: isWorkflowLoading } = useQuery({
    queryKey: ['workflow', id],
    queryFn: async () => {
      const res = await apiFetch(`${API_BASE}/workflows/${id}`);
      if (!res.ok) throw new Error('Failed to fetch workflow');
      const data = await res.json();
      return data;
    },
    // A flow paused on a failed message is waiting for someone: read it
    // often enough that the card appears, and goes once it is answered.
    refetchInterval: (q) => {
      const wf = q.state.data as any;
      return wf?.halt || String(wf?.status ?? '').startsWith('paused') ? 5_000 : 30_000;
    },
  });
  const flowActions = useFlowActions(id, workflow?.name);

  // Test runs the editor's simulation on the flow as saved. The connections
  // are read for their saved samples, which feed a source that has none of its
  // own. Every role may simulate a saved flow: it changes nothing.
  const flowVHost = (workflow as any)?.vhost;
  const { data: sources } = useQuery({
    queryKey: ['sources', flowVHost],
    queryFn: async () => {
      const vhostParam = (flowVHost && flowVHost !== 'all') ? `?vhost=${flowVHost}` : '';
      return (await apiFetch(`${API_BASE}/sources${vhostParam}`)).json();
    },
    enabled: Boolean(workflow),
  });
  const { testMutation, handleTest } = useSimulation(sources?.data, id);
  const hasSimulation = useWorkflowStore((s) => s.testResults != null);
  const promoteTarget = usePromoteTarget(id, workflow?.vhost, canPromote);

  const wsActive = activeTab === 'logs' && activePage === 1 && !debouncedSearch;
  const { data: logsResponse, isFetching: isLogsFetching } = useQuery({
    queryKey: ['logs', 'workflow', id, debouncedSearch, activePage],
    queryFn: async () => {
      let url = `${API_BASE}/logs?workflow_id=${id}&page=${activePage}&limit=${itemsPerPage}&search=${encodeURIComponent(debouncedSearch || '')}`;
      const res = await apiFetch(url);
      if (!res.ok) throw new Error('Failed to fetch logs');
      return res.json();
    },
    enabled: activeTab === 'logs',
    refetchInterval: wsActive ? false : 5000,
    staleTime: 5000,
    refetchOnWindowFocus: false,
  });

  useEffect(() => {
    if (activeTab !== 'logs') return;

    // Authenticated by the HttpOnly session cookie, sent on the same-origin
    // WebSocket handshake. No credential in the URL.
    // Re-opened after a drop: opened once, as it was, a server restart left
    // the live log list frozen for the life of the page.
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = `${protocol}//${window.location.host}/api/ws/logs?workflow_id=${encodeURIComponent(id)}`;
    return connectWithReconnect(() => wsUrl, (event) => {
      try {
        const payload = JSON.parse(event.data);
        if (Array.isArray(payload)) {
          setRealtimeLogs((prev) => {
            const combined = [...payload, ...prev];
            const seen = new Set<string>();
            const deduped: any[] = [];
            for (const l of combined) {
              const id = (l as any)?.id;
              if (id && !seen.has(id)) {
                seen.add(id);
                deduped.push(l);
              }
            }
            return deduped.slice(0, 100);
          });
        } else {
          setRealtimeLogs((prev) => {
            if (prev.some((l: any) => l.id === payload.id)) return prev;
            return [payload, ...prev].slice(0, 100);
          });
        }
      } catch (err) {
        console.error('Failed to parse log update', err);
      }
    });
  }, [id, activeTab]);

  // The status feed fills the same store the editor reads, so each step's
  // counts, latest record and problems, and each line's flow, show here too.
  // It used to keep only the engine status and drop the rest of every frame.
  // Cleared before the feed opens, so its first frame is not wiped by the
  // reset and nothing is left over from the last flow opened: the store
  // outlives the page.
  useEffect(() => {
    useWorkflowStore.setState({
      ...noLiveState(),
      workflowStatus: '',
      testResults: null,
      testRunGraph: null,
      simReplay: null,
      sampleInspectorOpened: false,
      sampleNodeId: null,
    });
  }, [id]);
  useWorkflowWebSockets(id, false, true, setEngineStatus);

  // A flow fed by a schedule draws its runs on the canvas: which step is
  // working, the lines a record crossed, and between runs when the next one
  // starts. A streaming flow keeps its rates. The editor shares the store, so
  // it is switched off again on the way out.
  const schedule = useFlowSchedule(id);
  useEffect(() => {
    useWorkflowStore.setState({ runView: schedule.scheduled });
  }, [schedule.scheduled]);
  useEffect(() => () => useWorkflowStore.setState({ runView: false, runReplay: null }), []);

  const logs = useMemo(() => {
    const fetchedLogs = (logsResponse as any)?.data || [];
    // Combine fetched logs with real-time logs, avoiding duplicates if possible
    // For simplicity, if we are on page 1 and no search, we show real-time logs at the top
    if (activePage === 1 && !debouncedSearch) {
      const logIds = new Set(realtimeLogs.map(l => l.id));
      return [...realtimeLogs, ...fetchedLogs.filter((l: any) => !logIds.has(l.id))];
    }
    return fetchedLogs;
  }, [logsResponse, realtimeLogs, activePage, debouncedSearch]);

  // Build a lookup of node id -> human-readable name so the Message Journey
  // can display the node's label instead of the confusing internal UUID.
  const nodeNameById = useMemo(() => {
    const map = new Map<string, string>();
    for (const node of ((workflow as any)?.nodes || []) as any[]) {
      const label = node?.config?.label || node?.name;
      if (node?.id && label) map.set(node.id, label);
    }
    return map;
  }, [workflow]);

  const sinkNodes = useMemo<SinkNode[]>(() => (((workflow as any)?.nodes || []) as any[])
    .filter((n) => n?.type === 'sink' && n?.id)
    .map((n) => ({ id: n.id, refId: n.ref_id || '', name: n?.config?.label || n?.name || n.id })), [workflow]);

  const selectedOutcome = useMemo(() => {
    const steps = (selectedTrace as any)?.steps;
    return Array.isArray(steps) && steps.length > 0 ? traceOutcome(steps as TraceStep[], sinkNodes) : null;
  }, [selectedTrace, sinkNodes]);

  const lastInitializedId = useRef<string | null>(null);

  useEffect(() => {
    if (workflow && lastInitializedId.current !== workflow.id) {
      lastInitializedId.current = workflow.id;
      const initialNodes = (workflow.nodes || []).map((node: any) => ({
        id: node.id,
        type: node.type,
        position: { x: node.x || 0, y: node.y || 0 },
        data: { 
          ...(node.config || {}), 
          ref_id: node.ref_id,
          label: node.config?.label || '',
        },
        draggable: false,
        selectable: true,
      }));

      const initialEdges = toViewEdges(workflow);

      // What the live view reads: the flow as the editor loads it, steps,
      // lines with the branch each leaves from, and settings, which a Test run
      // sends as they are; and its saved status until the feed reports the
      // engine's own.
      useWorkflowStore.setState({
        ...toStoreValues(workflow),
        workflowStatus: useWorkflowStore.getState().workflowStatus || workflow.status || 'Stopped',
      });
      setNodes(initialNodes);
      setEdges(initialEdges);
    }
  }, [workflow?.id, workflow?.active, setNodes, setEdges]);

  const totalItems = (logsResponse as any)?.total || 0;
  const totalPages = Math.ceil(totalItems / itemsPerPage);

  const getLevelColor = (level: string) => {
    switch (level) {
      case 'ERROR': return 'red';
      case 'WARN': return 'yellow';
      case 'INFO': return 'blue';
      case 'DEBUG': return 'gray';
      default: return 'gray';
    };
  };

  const viewDetails = (log: any) => {
    setSelectedLog(log);
    open();
  };

  const connectionNames = useConnectionNames((workflow as any)?.vhost, Boolean(workflow));
  // The step a paused flow is held at: the failed step, or the sink node
  // writing to the sink that refused the message.
  const halt = (workflow as any)?.halt;
  const pausedNodeId = halt
    ? (halt.node_id || (workflow as any)?.nodes?.find((n: any) => n.type === 'sink' && n.ref_id === halt.sink_id)?.id)
    : undefined;

  if (isWorkflowLoading) {
    return <Flex align="center" justify="center" h="100vh"><Text>Loading workflow details...</Text></Flex>;
  }

  if (!workflow) {
    return <Flex align="center" justify="center" h="100vh"><Text color="red">Workflow not found</Text></Flex>;
  }

  // Prefer the real-time engine status streamed over the status
  // WebSocket, falling back to the persisted workflow status.
  const state = flowState({ active: workflow.active, status: engineStatus?.engine_status || workflow.status });
  const where = [
    `Virtual host ${workflow.vhost || 'default'}`,
    workflow.worker_id ? `worker ${workflow.worker_id}` : null,
  ].filter(Boolean).join(' · ');

  const toggleButton = (
    <Button
      variant="default"
      leftSection={<Box component="i" aria-hidden className="hermod-dot" data-tone={workflow.active ? 'warn' : 'ok'} />}
      onClick={() => toggleMutation.mutate()}
      loading={toggleMutation.isPending}
    >
      {workflow.active ? 'Stop' : 'Turn on'}
    </Button>
  );

  return (
    <Box
      className="hermod-flow-page hermod-editor-page"
      h={{
        base: `calc(100dvh - var(--app-shell-header-offset, 0px) - ${FLOW_ACTIONS_HEIGHT})`,
        sm: 'calc(100dvh - var(--app-shell-header-offset, 0px))',
      }}
    >
        <FlowHeader
          back={{ to: '/workflows', label: 'Back to flows' }}
          title={<Title order={1} className="hermod-flow-title" title={workflow.name}>{workflow.name}</Title>}
          meta={(
            <>
              <StatePill tone={state.tone} fz="inherit">{state.label}</StatePill>
              <span aria-hidden>·</span>
              <span style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{where}</span>
              {workflow.cron && (
                <Badge color="indigo" variant="light" size="sm" leftSection={<IconClock size="0.8rem" />} style={{ flex: 'none' }}>{workflow.cron}</Badge>
              )}
            </>
          )}
          actions={workflow ? (
            <>
              {/* The editor's Test: a simulation that sends nothing to a sink and changes nothing in the flow. Any role may run it. */}
              <Button.Group aria-label="Test">
                <Button
                  variant="default"
                  leftSection={<IconRoute size="1rem" />}
                  onClick={() => { openTab('build'); handleTest(null); }}
                  loading={testMutation.isPending}
                >
                  Test
                </Button>
                <Menu position="bottom-end" withArrow shadow="md">
                  <Menu.Target>
                    <Button aria-label="More test actions" variant="default" px={10}>
                      <IconChevronDown size="1rem" />
                    </Button>
                  </Menu.Target>
                  <Menu.Dropdown>
                    <Menu.Item leftSection={<IconPlayerPlay size="1rem" />} onClick={() => { openTab('build'); handleTest(null); }}>Run simulation</Menu.Item>
                    <Menu.Item leftSection={<IconSettings size="1rem" />} onClick={() => { openTab('build'); useWorkflowStore.getState().setTestModalOpened(true); }}>Configure &amp; run…</Menu.Item>
                    {/* Run with input sends a real message through the flow, so it is an editor's; it lives here to keep the header on one row. */}
                    {canEdit && (
                      <>
                        <Menu.Divider />
                        <Menu.Item leftSection={<IconPlayerPlay size="1rem" />} onClick={() => setRunInputOpened(true)}>Run with input…</Menu.Item>
                      </>
                    )}
                    {hasSimulation && (
                      <>
                        <Menu.Divider />
                        <Menu.Item color="orange" leftSection={<IconEraser size="1rem" />} onClick={() => useWorkflowStore.getState().setTestResults(null)}>Clear simulation</Menu.Item>
                      </>
                    )}
                  </Menu.Dropdown>
                </Menu>
              </Button.Group>
              {canOperate && toggleButton}
              {canEdit && (
                <>
                  <Button leftSection={<IconPencil size="1rem" />} component={Link} to="/workflows/$id/edit" params={{ id } as any}>
                    Edit flow
                  </Button>
                  {canPromote && (
                    <DeployButton here={environment?.name || 'Here'} target={promoteTarget} onClick={() => setPromoteOpened(true)} />
                  )}
                </>
              )}
            </>
          ) : undefined}
          menu={canEdit ? (
            <Menu position="bottom-end" withArrow shadow="md">
              <Menu.Target>
                <ActionIcon aria-label="More" variant="subtle" color="gray" size={36} radius="md"><IconDots size="1.1rem" /></ActionIcon>
              </Menu.Target>
              <Menu.Dropdown>
                <Menu.Item leftSection={<IconDownload size="1rem" />} onClick={flowActions.exportJson}>Export JSON</Menu.Item>
                <Menu.Item leftSection={<IconCopy size="1rem" />} onClick={flowActions.clone}>Clone</Menu.Item>
                <Menu.Divider />
                <Menu.Item leftSection={<IconHistory size="1rem" />} onClick={() => openTab('history')}>Version history</Menu.Item>
                <Menu.Item leftSection={<IconShieldLock size="1rem" />} onClick={() => setComplianceOpened(true)}>Compliance report</Menu.Item>
                <Menu.Divider />
                <Menu.Item color="red" leftSection={<IconTrash size="1rem" />} onClick={flowActions.remove}>Delete flow</Menu.Item>
              </Menu.Dropdown>
            </Menu>
          ) : undefined}
        />

        <ComplianceReportModal workflowId={id} opened={complianceOpened} onClose={() => setComplianceOpened(false)} />

        {/* Every notice sits in one full-width band between the header and the
            canvas. On a desktop the page is a grid of header, tabs and canvas,
            and a card placed straight in it would fall into the next free cell:
            the first column under the canvas. */}
        <Box className="hermod-flow-notices">
          <ChangesMissingCard workflowId={id} canEdit={canEdit} />

          <PausedOnFailureCard
            workflowId={id}
            halt={(workflow as any)?.halt}
            canOperate={canOperate}
            nameOf={(ref) => connectionNames?.[ref]}
          />

          {pendingProposals > 0 && activeTab !== 'tuning' && (
            <Alert
              mt="md"
              color="blue"
              variant="light"
              icon={<IconFirstAidKit size="1rem" />}
              title={`${pendingProposals} self-healing fix${pendingProposals === 1 ? ' is' : 'es are'} waiting for review`}
            >
              <Group justify="space-between" wrap="wrap">
                <Text size="sm">
                  Hermod noticed repeated failures and proposed settings changes. Nothing changes until an editor approves one.
                </Text>
                <Button size="xs" variant="light" onClick={() => openTab('tuning')}>
                  Review fixes
                </Button>
              </Group>
            </Alert>
          )}
        </Box>

        {canPromote && (
          <ReleaseDialog
            title={`Deploy ${workflow.name}`}
            items={[{ workflow_id: id, version: 0 }]}
            opened={promoteOpened}
            onClose={() => setPromoteOpened(false)}
            versions={Array.isArray(versions) ? versions : []}
          />
        )}

        <SimulationInputModal onRun={() => testMutation.mutate(undefined)} isTesting={testMutation.isPending} />

        {canEdit && runInputOpened && (
          <RunWithInputModal
            opened
            onClose={() => setRunInputOpened(false)}
            workflow={workflow}
            onOpenRun={openRun}
          />
        )}

        <Tabs value={activeTab} onChange={openTab} className="hermod-flow-tabs" style={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' }}>
            <Tabs.List>
              {FLOW_TABS.map((t) => (
                <Tabs.Tab
                  key={t.value}
                  value={t.value}
                  rightSection={t.value === 'tuning' && pendingProposals > 0 ? (
                    <Badge size="xs" circle color="blue" aria-label={`${pendingProposals} pending`}>{pendingProposals}</Badge>
                  ) : undefined}
                >
                  {t.label}
                </Tabs.Tab>
              ))}
            </Tabs.List>

            <Box className="hermod-flow-canvas" style={{ display: 'flex', flexDirection: 'column' }}>
            {/* min-height: 0 holds the panel to the canvas frame. Without it a
                flex item grows to its content, and a long Last run list grew
                the whole tab past the frame, which cut it off unscrollable. */}
            <Tabs.Panel value="build" style={{ flex: 1, minHeight: 0, position: 'relative' }}>
              <ReactFlowProvider>
                <DetailFlowCanvas 
                  connectionNames={connectionNames}
                  schedule={schedule}
                  // A run can be opened only when its trace was kept.
                  onOpenRun={(workflow as any)?.trace_sample_rate > 0 ? openRun : undefined}
                  onOpenNode={(node) => setOpenNodeId(node.id)}
                  pausedNodeId={pausedNodeId}
                  nodes={nodes}
                  edges={edges}
                  onNodesChange={onNodesChange}
                  onEdgesChange={onEdgesChange}
                  setNodes={setNodes}
                />
              </ReactFlowProvider>
              <SampleInspector />
              {openNodeId && (
                <Suspense fallback={null}>
                  <NodeDetailsModal nodeId={openNodeId} onClose={() => setOpenNodeId(null)} sources={sources?.data} vhost={flowVHost} />
                </Suspense>
              )}
            </Tabs.Panel>

            <Tabs.Panel value="runs" style={{ flex: 1, overflow: 'hidden' }}>
              {activeTab === 'runs' && (
                <ScrollArea h="100%">
                  <TransactionRunsPanel workflowId={id} />
                  <ExecutionsPanel
                    workflowId={id}
                    canReplay={canOperate}
                    selectedRunId={selectedRunID}
                    onSelectRun={setSelectedRunID}
                  />
                </ScrollArea>
              )}
            </Tabs.Panel>

            <Tabs.Panel value="traces" style={{ flex: 1, overflow: 'hidden' }}>
              {/* A two-pane layout whose panes are bounded by the tab, so each
                  scrolls on its own. Not Mantine's Grid: it wraps the columns
                  in an inner element with no height, so a column's 100% had
                  nothing to resolve against and the journey grew to its full
                  length under the panel's overflow: hidden, out of reach. On a
                  phone it is one pane at a time: the list, then the journey. */}
              <Box className="hermod-traces" data-pane={phone && selectedTraceID ? 'journey' : 'list'}>
                <Box className="hermod-traces-list">
                  <Stack gap={0} h="100%">
                    <Box p="md" style={{ borderBottom: `1px solid ${isDark ? 'var(--mantine-color-dark-4)' : 'var(--mantine-color-gray-3)'}` }}>
                      <Text fw={700} size="sm">Recent Traces</Text>
                    </Box>
                    <FillScrollArea>
                      {isTracesLoading ? (
                        <Group justify="center" p="xl"><Loader size="sm" /></Group>
                      ) : (traces as any)?.length === 0 ? (
                        <Text p="md" size="sm" c="dimmed" ta="center">No traces found.</Text>
                      ) : (Array.isArray(traces) ? (traces as any[]).map((t: any) => (
                        <UnstyledButton 
                          key={t.message_id} 
                          onClick={() => setSelectedTraceID(t.message_id)}
                          p="sm"
                          style={{ 
                            width: '100%', 
                            borderBottom: `1px solid ${isDark ? 'var(--mantine-color-dark-4)' : 'var(--mantine-color-gray-2)'}`,
                            backgroundColor: selectedTraceID === t.message_id ? (isDark ? 'var(--mantine-color-dark-5)' : 'var(--mantine-color-blue-0)') : 'transparent'
                          }}
                        >
                          <Group justify="space-between" wrap="nowrap">
                            <Box style={{ flex: 1, overflow: 'hidden' }}>
                              <Text size="sm" fw={600} truncate>{t.message_id}</Text>
                              <Text size="xs" c="dimmed">{formatDateTime(t.created_at)}</Text>
                            </Box>
                            <TraceListStatus errorCount={t.error_count} />
                            <IconChevronRight size="1rem" color="var(--mantine-color-gray-5)" />
                          </Group>
                        </UnstyledButton>
                      )) : null)}
                    </FillScrollArea>
                    <Group
                      justify="space-between"
                      p="xs"
                      style={{ borderTop: `1px solid ${isDark ? 'var(--mantine-color-dark-4)' : 'var(--mantine-color-gray-3)'}` }}
                    >
                      <Button
                        size="xs"
                        variant="default"
                        leftSection={<IconArrowLeft size="0.9rem" />}
                        disabled={traceCursors.length === 0 || isTracesLoading}
                        onClick={() => setTraceCursors((c) => c.slice(0, -1))}
                      >
                        Previous
                      </Button>
                      <Text size="xs" c="dimmed">Page {traceCursors.length + 1}</Text>
                      <Button
                        size="xs"
                        variant="default"
                        rightSection={<IconChevronRight size="0.9rem" />}
                        disabled={!Array.isArray(traces) || (traces as any[]).length < TRACES_PER_PAGE || isTracesLoading}
                        onClick={() => {
                          const page = traces as any[];
                          const last = page[page.length - 1]?.created_at;
                          if (last) setTraceCursors((c) => [...c, last]);
                        }}
                      >
                        Next
                      </Button>
                    </Group>
                  </Stack>
                </Box>
                <Box className="hermod-traces-journey">
                  {phone && selectedTraceID && (
                    <Box px="xs" py={6} style={{ borderBottom: '1px solid var(--mantine-color-default-border)' }}>
                      <Button
                        variant="subtle"
                        size="compact-sm"
                        leftSection={<IconArrowLeft size="0.9rem" />}
                        onClick={() => setSelectedTraceID(null)}
                      >
                        All traces
                      </Button>
                    </Box>
                  )}
                  <FillScrollArea p={phone ? 'sm' : 'md'}>
                    {!selectedTraceID ? (
                      <Stack h="100%" align="center" justify="center" py={100} gap="xs">
                        <IconTimeline size="3rem" color="var(--mantine-color-gray-3)" />
                        <Text c="dimmed">Select a message trace to see its journey</Text>
                      </Stack>
                    ) : isTraceDetailLoading ? (
                      <Group justify="center" py={100}><Loader size="md" /></Group>
                    ) : selectedTrace ? (
                      <Stack gap={phone ? 'md' : 'xl'}>
                        <Box miw={0}>
                          <Title order={phone ? 5 : 4} mb={phone ? 2 : 'xs'}>Message Journey</Title>
                          <Text size={phone ? 'xs' : 'sm'} c="dimmed" truncate>Tracking ID: <Code>{selectedTraceID}</Code></Text>
                        </Box>

                        {selectedOutcome && (
                          <TraceOutcomeBanner outcome={selectedOutcome} nodeName={(nid) => nodeNameById.get(nid) || sinkNodes.find((sn) => sn.refId === nid)?.name} />
                        )}

                        {/* Inset by half a marker: each step's marker hangs
                            13px left of its line and the scroll area clips it. */}
                        <Stack gap={0} pl={phone ? 12 : 14}>
                          {Array.isArray((selectedTrace as any)?.steps) && ((selectedTrace as any).steps as TraceStep[]).map((step, idx) => (
                            <JourneyStep key={idx} step={step} nodeName={nodeNameById.get(step.node_id)} compact={!!phone} editorHref={`/workflows/${encodeURIComponent(id)}/edit`} />
                          ))}
                        </Stack>
                      </Stack>
                    ) : (
                      <Alert color="red">Failed to load trace details.</Alert>
                    )}
                  </FillScrollArea>
                </Box>
              </Box>
            </Tabs.Panel>

            <Tabs.Panel value="history" style={{ flex: 1, overflow: 'hidden' }}>
              <ScrollArea h="100%" p="md">
                <Stack gap="md">
                  <Box>
                    <Title order={4} mb="xs">Workflow History</Title>
                    <Text size="sm" c="dimmed">View and restore previous versions of this workflow.</Text>
                  </Box>

                  {isVersionsLoading ? (
                    <Group justify="center" p="xl"><Loader size="md" /></Group>
                  ) : (versions as any)?.length === 0 ? (
                    <Alert color="gray" icon={<IconInfoCircle size="1rem" />}>
                      No history found for this workflow. Versions are created automatically when you save changes.
                    </Alert>
                  ) : (
                    <Table.ScrollContainer minWidth={700}>
                      <Table verticalSpacing="sm" highlightOnHover>
                      <Table.Thead>
                        <Table.Tr>
                          <Table.Th style={{ width: 80 }}>Version</Table.Th>
                          <Table.Th style={{ width: 180 }}>Timestamp</Table.Th>
                          <Table.Th style={{ width: 120 }}>Created By</Table.Th>
                          <Table.Th>Message</Table.Th>
                          <Table.Th style={{ width: 150 }}>Actions</Table.Th>
                        </Table.Tr>
                      </Table.Thead>
                      <Table.Tbody>
                        {(Array.isArray(versions) ? versions : []).map((v: any) => (
                          <Table.Tr key={v.id}>
                            <Table.Td><Badge size="md">v{v.version}</Badge></Table.Td>
                            <Table.Td><Text size="sm">{formatDateTime(v.created_at)}</Text></Table.Td>
                            <Table.Td><Text size="sm">{v.created_by}</Text></Table.Td>
                            <Table.Td><Text size="sm">{v.message}</Text></Table.Td>
                            <Table.Td>
                              <Button 
                                variant="light" 
                                size="xs" 
                                color="orange" 
                                leftSection={<IconRotateDot size="0.8rem" />}
                                onClick={() => void restoreVersion(v.version)}
                                loading={rollbackMutation.isPending}
                              >
                                Restore
                              </Button>
                            </Table.Td>
                          </Table.Tr>
                        ))}
                      </Table.Tbody>
                    </Table>
                    </Table.ScrollContainer>
                  )}
                </Stack>
              </ScrollArea>
            </Tabs.Panel>

            <Tabs.Panel value="debugger" style={{ flex: 1, overflow: 'hidden' }}>
              <WorkflowDebugger workflowId={id} />
            </Tabs.Panel>

            <Tabs.Panel value="tuning" p="md" style={{ flex: 1, overflow: 'hidden' }}>
              <ScrollArea h="100%">
                <Stack gap="xl">
                  <Box>
                    <Title order={4} mb="xs">Stability and optimization</Title>
                    <Text size="sm" c="dimmed">Live readings from the running engine, refreshed every second.</Text>
                  </Box>

                  <TuningMetrics
                    active={Boolean(workflow.active)}
                    status={engineStatus}
                    nodeNames={nodeNameById}
                    connectionNames={connectionNames}
                  />
                  <Divider />
                  <Box>
                    <Title order={4} mb="xs">Recommendations</Title>
                    <Text size="sm" c="dimmed" mb="md">What Hermod would change to make this flow faster or steadier, read from its recent readings. Nothing changes on its own.</Text>
                    <Recommendations workflowId={id} canApply={canEdit} report={insights.data} isLoading={insights.isLoading} error={insights.error as Error | null} />
                  </Box>
                  <Divider />
                  <Box>
                    <Title order={4} mb="xs">Databases</Title>
                    <Text size="sm" c="dimmed" mb="md">What Hermod did by itself on each database this flow reaches, and what only you can change.</Text>
                    <DatabaseCards workflowId={id} nodeNames={nodeNameById} enabled={activeTab === 'tuning'} />
                  </Box>
                  <Divider />
                  <Box>
                    <Title order={4} mb="xs">Lookup queries and indexes</Title>
                    <Text size="sm" c="dimmed" mb="md">Hermod plans each DB Lookup step&apos;s query on its source, without running it, and says which index it uses, of what type, and which would serve it better. Nothing changes on its own.</Text>
                    <LookupPlans workflowId={id} canCheck={canEdit} />
                  </Box>
                  <Divider />
                  {/* Proposals and Optimization were two tabs; both are Hermod suggesting how the flow could run better, so they are one. */}
                  <Box>
                    <Title order={4} mb="xs">Suggested fixes</Title>
                    <Text size="sm" c="dimmed" mb="md">Settings changes Hermod proposes, after repeated failures or from a recommendation above. Nothing changes until an editor approves one.</Text>
                    {activeTab === 'tuning' && <ProposalsPanel workflowId={id} canDecide={canEdit} />}
                  </Box>
                </Stack>
              </ScrollArea>
            </Tabs.Panel>

            <Tabs.Panel value="logs" p="md" style={{ flex: 1, overflow: 'hidden', display: 'flex', flexDirection: 'column' }}>
               <Stack gap="md" style={{ height: '100%' }}>
                  <Group justify="space-between">
                    <TextInput 
                      placeholder="Search logs..." 
                      leftSection={<IconSearch size="0.8rem" />}
                      value={search}
                      onChange={(e) => {
                        setSearch(e.currentTarget.value);
                        setPage(1);
                        setRealtimeLogs([]);
                      }}
                      style={{ width: 300 }}
                    />
                    <Group>
                       {activePage === 1 && !search && (
                         <Badge variant="dot" color="green" size="sm">Live</Badge>
                       )}
                       <Tooltip label="Refresh">
                          <ActionIcon aria-label="Refresh workflow logs" variant="light" onClick={() => queryClient.invalidateQueries({ queryKey: ['logs', 'workflow', id] })} loading={isLogsFetching}>
                            <IconRefresh size="1rem" />
                          </ActionIcon>
                       </Tooltip>
                    </Group>
                  </Group>

                  <FillScrollArea>
                    <Table.ScrollContainer minWidth={700}>
                      <Table verticalSpacing="xs" layout="fixed">
                      <Table.Thead>
                        <Table.Tr>
                          <Table.Th w={180}>Timestamp</Table.Th>
                          <Table.Th w={100}>Level</Table.Th>
                          <Table.Th>Message</Table.Th>
                          <Table.Th w={150}>Action</Table.Th>
                          <Table.Th w={50}></Table.Th>
                        </Table.Tr>
                      </Table.Thead>
                      <Table.Tbody>
                        {Array.isArray(logs) && logs.map((log: any) => (
                          <Table.Tr key={log.id}>
                            <Table.Td>
                              <Text size="xs" truncate="end">{formatDateTime(log.timestamp)}</Text>
                            </Table.Td>
                            <Table.Td>
                              <Badge color={getLevelColor(log.level)} variant="light" size="sm">
                                {log.level}
                              </Badge>
                            </Table.Td>
                            <Table.Td>
                              <Text size="sm" fw={500} truncate="end" title={log.message}>{log.message}</Text>
                            </Table.Td>
                            <Table.Td>
                              {log.action && <Badge variant="outline" size="xs">{log.action}</Badge>}
                            </Table.Td>
                            <Table.Td>
                              <ActionIcon aria-label="View log details" variant="subtle" onClick={() => viewDetails(log)}>
                                <IconEye size="1rem" />
                              </ActionIcon>
                            </Table.Td>
                          </Table.Tr>
                        ))}
                        {logs.length === 0 && !isLogsFetching && (
                          <Table.Tr>
                            <Table.Td colSpan={5}>
                              <Text ta="center" c="dimmed" py="xl">No logs found for this workflow.</Text>
                            </Table.Td>
                          </Table.Tr>
                        )}
                      </Table.Tbody>
                    </Table>
                    </Table.ScrollContainer>
                  </FillScrollArea>

                  {totalPages > 1 && (
                    <Group justify="center" pt="md">
                      <Pagination 
                        total={totalPages} 
                        value={activePage} 
                        onChange={(p) => {
                          setPage(p);
                          setRealtimeLogs([]);
                        }} 
                        size="sm" 
                      />
                    </Group>
                  )}
               </Stack>
            </Tabs.Panel>
            </Box>
        </Tabs>

      <Modal opened={opened} onClose={close} title="Log Details" size="lg">
        {selectedLog && (
          <Stack gap="md">
            <Group justify="space-between">
              <Badge color={getLevelColor(selectedLog.level)}>{selectedLog.level}</Badge>
              <Text size="xs" c="dimmed">{formatDateTime(selectedLog.timestamp)}</Text>
            </Group>
            
            <Box>
              <Text fw={700} size="sm" mb={4}>Message</Text>
              <Paper withBorder p="xs" bg="var(--mantine-color-body)">
                <Code block style={{ whiteSpace: 'pre-wrap', wordBreak: 'break-all' }}>
                  {(() => {
                    try {
                      if (selectedLog.message.trim().startsWith('{') || selectedLog.message.trim().startsWith('[')) {
                        return JSON.stringify(JSON.parse(selectedLog.message), null, 2);
                      }
                    } catch {}
                    return selectedLog.message;
                  })()}
                </Code>
              </Paper>
            </Box>

            <Group grow>
              <Box>
                <Text fw={700} size="sm">Action</Text>
                <Text size="sm">{selectedLog.action || '-'}</Text>
              </Box>
              <Box>
                <Text fw={700} size="sm">Workflow ID</Text>
                <Text size="sm" style={{ fontFamily: 'monospace' }}>{selectedLog.workflow_id || '-'}</Text>
              </Box>
            </Group>

            <Group grow>
              <Box>
                <Text fw={700} size="sm">Source ID</Text>
                <Text size="sm" style={{ fontFamily: 'monospace' }}>{selectedLog.source_id || '-'}</Text>
              </Box>
              <Box>
                <Text fw={700} size="sm">Sink ID</Text>
                <Text size="sm" style={{ fontFamily: 'monospace' }}>{selectedLog.sink_id || '-'}</Text>
              </Box>
            </Group>

            {selectedLog.data && (
              <Box>
                <Text fw={700} size="sm">Data</Text>
                <ScrollArea h="100%">
                  <Code block>{selectedLog.data}</Code>
                </ScrollArea>
              </Box>
            )}
          </Stack>
        )}
      </Modal>
    </Box>
  );
}


