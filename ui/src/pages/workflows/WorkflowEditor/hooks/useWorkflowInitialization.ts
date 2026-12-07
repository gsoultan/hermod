import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { MarkerType } from '@xyflow/react';
import { apiFetch } from '@/api';
import { notifications } from '@mantine/notifications';
import { useWorkflowStore } from '../store/useWorkflowStore';
import { persistedSnapshot } from '../store/persistedSnapshot';
import { clearDraftWorkflow, peekDraftWorkflow } from '@/lib/draftWorkflow';
import { unroutedBranchEdges } from '../nodes/branchHandleId';

const API_BASE = '/api';

/** The store state a server workflow is drawn from. */
export function toStoreValues(workflow: any): any {
  const newValues: any = {
    name: workflow.name || '',
    vhost: workflow.vhost || 'default',
    workerID: workflow.worker_id || '',
    active: workflow.active || false,
    workflowStatus: workflow.status || 'Stopped',
    deadLetters: workflow.dead_letters || false,
    // A workflow saved before the choice existed says it with the switch.
    onFailure: workflow.on_failure || (workflow.dead_letters ? 'dead_letter' : 'leave_on_source'),
    deadLetterKeyFields: workflow.dead_letter_key_fields || [],
    dlqThreshold: workflow.dlq_threshold || 0,
    prioritizeDLQ: workflow.prioritize_dlq || false,
    maxRetries: workflow.max_retries || 3,
    retryInterval: workflow.retry_interval || '100ms',
    reconnectInterval: workflow.reconnect_interval || '30s',
    schemaType: workflow.schema_type || '',
    schema: workflow.schema || '',
    tags: workflow.tags || [],
    dryRun: workflow.dry_run || false,
    workspaceID: workflow.workspace_id || '',
    cpuRequest: workflow.cpu_request || 0,
    memoryRequest: workflow.memory_request || 0,
    throughputRequest: workflow.throughput_request || 0,
    idleTimeout: workflow.idle_timeout || '',
    tier: workflow.tier || 'Hot',
    cron: workflow.cron || '',
    retentionDays: workflow.retention_days !== undefined ? workflow.retention_days : null,
    // The server omits trace_sample_rate when it is 0, so a missing field means
    // recording is off. Reading it as 1.0 turned recording back on for every
    // message the next time anything in the flow was saved.
    traceSampleRate: typeof workflow.trace_sample_rate === 'number' ? workflow.trace_sample_rate : 0,
    traceRetention: workflow.trace_retention || '7d',
    auditRetention: workflow.audit_retention || '30d',
    historyOpened: false,
  };

  newValues.nodes = (workflow.nodes || []).map((node: any) => ({
    id: node.id,
    type: node.type,
    position: { x: node.x || 0, y: node.y || 0 },
    data: { ...(node.config || {}), ref_id: node.ref_id }
  }));

  newValues.edges = (workflow.edges || []).map((edge: any) => ({
    id: edge.id,
    source: edge.source_id,
    target: edge.target_id,
    sourceHandle: edge.source_handle,
    targetHandle: edge.target_handle,
    type: 'live',
    data: edge.config,
    // No React Flow `animated`: it ran its own dash on every edge of an active
    // workflow, whether or not anything was flowing. LiveEdge draws motion
    // from the measured rate instead.
    markerEnd: {
      type: MarkerType.ArrowClosed,
      width: 20,
      height: 20,
      color: 'var(--mantine-color-gray-5)',
    }
  }));
  // A simulation describes the workflow it ran on. The store outlives this
  // page, so without this the next workflow opened was drawn with the last
  // one's result.
  newValues.testResults = null;
  newValues.testRunGraph = null;
  newValues.simReplay = null;
  // Same for each node's own preview: it ran on this workflow's nodes.
  newValues.nodePreviews = {};
  return newValues;
}

/**
 * values without the edges out of a switch or router that name none of its
 * cases or rules, and how many were dropped. Such an edge never carries a
 * message, and the server refuses to save one; it is left over from renaming a
 * case before the editor moved its edges with it. The baseline stays the
 * server's version, so the removal shows as an unsaved change to save.
 */
function withoutUnroutedEdges(values: any): { values: any; dropped: number } {
  const stale = new Set(unroutedBranchEdges(values.nodes, values.edges).map((e: any) => e.id));
  if (stale.size === 0) return { values, dropped: 0 };
  return { values: { ...values, edges: values.edges.filter((e: any) => !stale.has(e.id)) }, dropped: stale.size };
}

function notifyDroppedEdges(wId: string, dropped: number) {
  if (dropped === 0) return;
  notifications.show({
    id: `workflow-unrouted-edges-${wId}`,
    title: dropped === 1 ? 'Removed a connection to a missing case' : `Removed ${dropped} connections to missing cases`,
    message:
      'A switch or router case was renamed after its connection was drawn, so the connection ' +
      'never carried a message. Check every case still has a connection, then save.',
    color: 'orange',
    autoClose: false,
  });
}

/**
 * What the editor shows of a running workflow, and the node open in it. The
 * store outlives this page, so without clearing these the next workflow opened
 * showed the last one's logs, status and samples. A reload of the same
 * workflow keeps them: the status socket is still reporting on it.
 */
export function noLiveState() {
  return {
    logs: [],
    sourceStatus: '',
    sinkStatuses: {},
    nodeMetrics: {},
    nodeErrorMetrics: {},
    nodeSamples: {},
    sinkCBStatuses: {},
    sinkBufferFill: {},
    workflowDeadLetterCount: 0,
    edgeFlows: {},
    nodeErrorFlows: {},
    nodeBusy: {},
    nodeHeld: {},
    nodeLatencies: {},
    statusFeedStale: false,
    liveRun: null,
    shownRun: null,
    runReplay: null,
    selectedNode: null,
  };
}

/** A new workflow before anything is added to it. */
function blankWorkflow(selectedVHost: string) {
  return {
    name: 'New Workflow',
    vhost: selectedVHost === 'all' ? 'default' : selectedVHost,
    worker_id: '',
    nodes: [],
    edges: [],
  };
}

export function useWorkflowInitialization(id: string, selectedVHost: string) {
  const isNew = !id || id === 'new';
  const lastInitializedId = useRef<string | null>(null);
  // A drafted workflow handed over by the builder (lib/draftWorkflow), taken
  // once when a new workflow opens. It has its own query key so a cached blank
  // "new" workflow cannot stand in for it.
  const [draft] = useState(() => (isNew ? peekDraftWorkflow() : null));
  const [draftKey] = useState(() => (draft ? `draft-${Date.now()}` : null));
  useEffect(() => {
    if (draft) clearDraftWorkflow();
  }, [draft]);

  const { data: workflow, isLoading } = useQuery({
    queryKey: draftKey ? ['workflow', 'new', draftKey] : ['workflow', id || 'new'],
    queryFn: async () => {
      if (isNew && draft) {
        // Opened, never saved and never started: no id, so Save creates it,
        // and inactive whatever the draft says.
        const { id: _ignored, ...rest } = draft as any;
        return { ...rest, active: false, status: '' };
      }
      if (isNew) return blankWorkflow(selectedVHost);
      const res = await apiFetch(`${API_BASE}/workflows/${id}`);
      return res.json();
    },
    // Coming back to the tab is when an edit made elsewhere is noticed. It
    // only ever replaces a canvas with nothing unsaved; see the effect below.
    refetchOnWindowFocus: !isNew,
  });

  const workerID = useWorkflowStore(state => state.workerID);

  useEffect(() => {
    if (isNew && !workerID) {
      apiFetch(`${API_BASE}/workers/recommend`)
        .then(res => res.json())
        .then(data => {
          if (data && data.id) {
            useWorkflowStore.getState().setWorkerID(data.id);
          }
        })
        .catch(err => console.error('Failed to fetch recommended worker', err));
    }
  }, [isNew, workerID]);

  // The server version the newer-version warning was last shown for, so a
  // refetch of the same version does not raise it again.
  const warnedFor = useRef<string | null>(null);

  useEffect(() => {
    const wId = id || 'new';
    if (!workflow) return;

    const values = toStoreValues(workflow);
    const serverSnap = persistedSnapshot(values);

    if (lastInitializedId.current !== wId) {
      lastInitializedId.current = wId;
      warnedFor.current = null;
      // A draft is not on the server: measured against a blank workflow, the
      // whole draft counts as unsaved edits.
      const baseline = draft ? persistedSnapshot(toStoreValues(blankWorkflow(selectedVHost))) : serverSnap;
      const cleaned = withoutUnroutedEdges(values);
      useWorkflowStore.setState({ ...cleaned.values, ...noLiveState(), persistedBaseline: baseline });
      notifyDroppedEdges(wId, cleaned.dropped);
      return;
    }
    // Nothing on the server can be newer than a draft that was never saved,
    // and treating a refetch of it as one would mark the draft as saved.
    if (draft) return;

    // A later fetch of the same workflow: a rollback, a save coming back, or
    // an edit made somewhere else. The canvas used to ignore all of them, so
    // a rollback was overwritten by the next Save of the graph it replaced.
    const state = useWorkflowStore.getState();
    // persistedBaseline is also moved by a save, to what the save sent.
    if (serverSnap === state.persistedBaseline) return;

    const localSnap = persistedSnapshot(state);
    if (serverSnap === localSnap) {
      useWorkflowStore.setState({ persistedBaseline: serverSnap });
      return;
    }

    if (localSnap === state.persistedBaseline) {
      warnedFor.current = null;
      const { selectedNode } = state;
      const cleaned = withoutUnroutedEdges(values);
      notifyDroppedEdges(wId, cleaned.dropped);
      useWorkflowStore.setState({
        ...cleaned.values,
        persistedBaseline: serverSnap,
        // The open node's panel reads this copy, so it moves to the reloaded
        // node, or closes if the new version no longer has it.
        selectedNode: selectedNode
          ? values.nodes.find((n: any) => n.id === selectedNode.id) ?? null
          : null,
      });
      return;
    }

    // Unsaved edits on an older version. They are the operator's and stay;
    // what they need to know is that saving replaces the newer version.
    if (warnedFor.current === serverSnap) return;
    warnedFor.current = serverSnap;
    notifications.show({
      id: `workflow-newer-version-${wId}`,
      title: 'A newer version of this workflow was saved',
      message:
        'Your unsaved changes are kept. Saving now will replace the newer version; ' +
        'reload the page to discard your changes and open it instead.',
      color: 'orange',
      autoClose: false,
    });
  }, [id, workflow, draft, selectedVHost]);

  return { workflow, isLoading, isNew };
}
