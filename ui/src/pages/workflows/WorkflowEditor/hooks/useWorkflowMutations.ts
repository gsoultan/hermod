import { useCallback, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import { notifications } from '@mantine/notifications';
import { keepSecretsQuery, refusedMove, type MovePlan } from '@/lib/vhostMove';
import { useVHostMoveStore } from '../store/useVHostMoveStore';
import { moveSummary } from '../components/moveSummary';
import { apiFetch } from '@/api';
import { useShallow } from 'zustand/react/shallow';
import { useWorkflowStore } from '../store/useWorkflowStore';
import { useSimulation } from './useSimulation';
import type { Source, Sink } from '@/types';
import { resolveSampleSource, sampleTableFor, simulationInputs } from '../sampleCapture';
import { savedNodeConfig } from '../store/savedNode';
import { persistedSnapshot } from '../store/persistedSnapshot';
import { errorMessage } from '@/lib/errorFields';

const API_BASE = '/api';

type SaveVars = { leaving?: boolean; stay?: boolean };

type RefreshOutcome = { color: string; title: string; message: string; autoClose: number };

/**
 * What the refresh notification says once the run has settled. It is the one
 * place the operator hears about the refresh, so it has to say where the new
 * sample stopped: a source that could not be sampled, or a node that failed on
 * the new data — everything after that node can only show what reached it.
 */
function refreshOutcome(o: {
  sourceName?: string;
  /** A fresh sample was fetched; false when the node had no source to ask. */
  sampled: boolean;
  captureError: string | null;
  branchSeeded: boolean;
  failures: string[];
}): RefreshOutcome {
  if (o.captureError && !o.branchSeeded) {
    return {
      color: 'orange',
      title: 'Could not refresh fields',
      message: `Could not fetch a sample from ${o.sourceName}: ${o.captureError}`,
      autoClose: 8000,
    };
  }
  const notes: string[] = [];
  if (o.captureError) {
    notes.push(`Could not fetch a new sample from ${o.sourceName} (${o.captureError}), so its nodes show the last one.`);
  }
  if (o.failures.length > 0) {
    notes.push(`Failed on the new data — ${o.failures.join('; ')}. Nodes after it show what reached it.`);
  }
  if (notes.length > 0) {
    return {
      color: 'orange',
      title: o.captureError ? 'Fields refreshed from the last sample' : 'Fields refreshed, but a node failed',
      message: notes.join(' '),
      autoClose: 8000,
    };
  }
  return {
    color: 'green',
    title: 'Fields refreshed',
    message: o.sampled
      ? 'Every node downstream now reads the new sample.'
      : 'Re-ran the workflow on the samples it already had.',
    autoClose: 2500,
  };
}

/** Each node that reported an error in a run, as "label: error". */
function previewFailures(steps: any[] | undefined, nodes: { id: string; data?: any }[]): string[] {
  const failed = new Map<string, string>();
  for (const step of steps ?? []) {
    if (!step?.error || failed.has(step.node_id)) continue;
    const label = nodes.find((n) => n.id === step.node_id)?.data?.label || step.node_id;
    failed.set(step.node_id, `${label}: ${step.error}`);
  }
  return [...failed.values()];
}

export function useWorkflowMutations(
  id: string, 
  isNew: boolean, 
  sourcesData: Source[] | undefined,
  setSaveConfirmOpened: (opened: boolean) => void
) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  
  const { 
    name, active, selectedNode,
    setWorkflowStatus, setActive, setTestResults,
    updateNodeConfig, setSettingsOpened, setSelectedNode
  } = useWorkflowStore(useShallow(state => ({
    name: state.name, active: state.active, selectedNode: state.selectedNode,
    setWorkflowStatus: state.setWorkflowStatus, setActive: state.setActive,
    setTestResults: state.setTestResults,
    updateNodeConfig: state.updateNodeConfig, setSettingsOpened: state.setSettingsOpened,
    setSelectedNode: state.setSelectedNode,
  })));

  const [refreshing, setRefreshing] = useState(false);

  const { testMutation, handleTest } = useSimulation(sourcesData);
  const { mutateAsync: runSimulationAsync } = testMutation;

  const saveMutation = useMutation({
    // leaving: the save was asked for on the way out of the editor, which
    // continues to wherever the operator was going instead of the list.
    // stay: the save happened behind the scenes while the operator is still
    // building (a node's settings were submitted), so a new workflow reopens
    // in the editor under the id it was just given instead of the list.
    mutationFn: async (_vars?: SaveVars) => {
      const s = useWorkflowStore.getState();
      const payload = {
        name: s.name,
        vhost: s.vhost,
        active: s.active,
        status: s.workflowStatus,
        worker_id: s.workerID,
        dead_letters: s.deadLetters,
        on_failure: s.onFailure,
        dead_letter_key_fields: s.deadLetterKeyFields,
        dlq_threshold: s.dlqThreshold,
        prioritize_dlq: s.prioritizeDLQ,
        max_retries: s.maxRetries,
        retry_interval: s.retryInterval,
        reconnect_interval: s.reconnectInterval,
        idle_timeout: s.idleTimeout,
        tier: s.tier,
        dry_run: s.dryRun,
        workspace_id: s.workspaceID,
        cpu_request: s.cpuRequest,
        memory_request: s.memoryRequest,
        throughput_request: s.throughputRequest || 0,
        cron: s.cron,
        retention_days: s.retentionDays,
        trace_sample_rate: s.traceSampleRate,
        trace_retention: s.traceRetention,
        audit_retention: s.auditRetention,
        schema_type: s.schemaType,
        schema: s.schema,
        tags: s.tags,
        nodes: s.nodes.map(n => ({
          id: n.id,
          type: n.type,
          ref_id: n.data.ref_id,
          config: savedNodeConfig(n),
          x: n.position.x,
          y: n.position.y
        })),
        edges: s.edges.map(e => ({
          id: e.id,
          source_id: e.source,
          target_id: e.target,
          source_handle: e.sourceHandle,
          target_handle: e.targetHandle,
          config: e.data
        })),
      };
      // Taken from the same state as the payload: edits made while the
      // request is in flight are still unsaved when it returns.
      const sent = persistedSnapshot(s);
      const res = isNew
        ? await apiFetch(`${API_BASE}/workflows`, {
            method: 'POST',
            body: JSON.stringify(payload)
          })
        : await saveExisting(`${API_BASE}/workflows/${id}${keepSecretsQuery(useVHostMoveStore.getState().keep)}`, payload);
      // The server now holds what was sent, so a newer version arriving later
      // is measured against it rather than against the version first loaded.
      useWorkflowStore.setState({ persistedBaseline: sent });
      return res;
    },
    onSuccess: async (data, vars) => {
      // A save under another vhost says what happened to each connection.
      const moved = await movedConnections(data);
      if (moved) {
        useVHostMoveStore.getState().reset();
        queryClient.invalidateQueries({ queryKey: ['vhost-secrets'] });
        notifications.show({ title: `Moved to ${moved.to}`, message: moveSummary(moved), color: 'green', autoClose: 12_000 });
        queryClient.invalidateQueries({ queryKey: ['sources'] });
        queryClient.invalidateQueries({ queryKey: ['sinks'] });
        queryClient.invalidateQueries({ queryKey: ['connection-usage'] });
      } else {
        notifications.show({ title: 'Success', message: 'Workflow saved successfully', color: 'green' });
      }
      if (!isNew && active) {
        setWorkflowStatus('Restarting');
      }
      queryClient.invalidateQueries({ queryKey: ['workflows'] });
      // The server keeps a credential typed into a step as a vhost secret and
      // answers with {{secret.NAME}} in its place; reload so the canvas holds
      // the reference, not the plaintext.
      if (!isNew) queryClient.invalidateQueries({ queryKey: ['workflow', id] });
      if (!isNew || vars?.leaving) return;
      const created = vars?.stay ? await createdId(data) : null;
      if (created) {
        // replace: /workflows/new must not stay in history, or Back would
        // open a blank editor whose next save creates the workflow again.
        navigate({ to: '/workflows/$id/edit', params: { id: created }, replace: true } as any);
        return;
      }
      navigate({ to: '/workflows' });
    }
  });

  const toggleMutation = useMutation({
    mutationFn: async () => {
      const res = await apiFetch(`${API_BASE}/workflows/${id}/toggle`, { method: 'POST', silent: true });
      if (!res.ok) throw new Error(await res.text());
      return res.json();
    },
    onSuccess: (data) => {
      setActive(data.active);
      setWorkflowStatus(data.status);
      notifications.show({ 
        title: data.active ? 'Workflow Started' : 'Workflow Stopped', 
        message: `Workflow ${name} is now ${data.status.toLowerCase()}`, 
        color: data.active ? 'green' : 'gray' 
      });
      queryClient.invalidateQueries({ queryKey: ['workflow', id] });
    },
    onError: (err: any) => {
      if (err.message?.includes('already running')) {
        setActive(true);
        setWorkflowStatus('Running');
        queryClient.invalidateQueries({ queryKey: ['workflow', id] });
      } else {
        notifications.show({
          id: `workflow-toggle-error-${id}`,
          title: 'Action Failed',
          message: err.message,
          color: 'red'
        });
      }
    }
  });

  const rebuildMutation = useMutation({
    mutationFn: async (fromOffset: number) => {
      const res = await apiFetch(`${API_BASE}/workflows/${id}/rebuild`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ from_offset: fromOffset }),
        silent: true,
      });
      if (!res.ok) {
        const err = await res.json();
        throw new Error(err.error || 'Failed to start rebuild');
      }
      return res.json();
    },
    onSuccess: () => {
      notifications.show({
        title: 'Rebuild Started',
        message: 'Projection rebuilding has started in the background.',
        color: 'blue',
      });
    },
    onError: (err: any) => {
      notifications.show({
        id: `workflow-rebuild-error-${id}`,
        title: 'Rebuild Failed',
        message: err.message,
        color: 'red',
      });
    },
  });


  // Fetch a source's sample and store it, so AVAILABLE FIELDS has something to
  // read. Shared by the refresh icon and by the automatic capture that runs
  // when a node opens with no fields; the icon additionally re-runs the
  // preview, which the automatic path deliberately does not.
  //
  // `silent` suppresses apiFetch's own error toast: a failure the operator
  // asked for should say so loudly, one they never asked for should not throw a
  // red banner over the canvas.
  const captureSample = useCallback(async (source: any, opts: { silent?: boolean } = {}) => {
    const res = await apiFetch(`${API_BASE}/sources/sample`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        source: { type: source.type, config: source.config },
        table: sampleTableFor(source.config),
      }),
      silent: opts.silent,
    });

    const sampleMsg = await res.json();
    if (sampleMsg && typeof sampleMsg === 'object') {
      if (typeof sampleMsg.after === 'string') {
        try { sampleMsg.after = JSON.parse(sampleMsg.after); } catch {}
      }
      if (typeof sampleMsg.before === 'string') {
        try { sampleMsg.before = JSON.parse(sampleMsg.before); } catch {}
      }
    }

    // Sent to the sample endpoint rather than PUT back through the source, so
    // the only column that travels is the one being captured. Storing this
    // through the full update meant spreading `source` — a copy taken from a
    // cached list — over the row, which reverted any config edit made since
    // that copy was fetched and rewound the cursor if the engine had moved on.
    // The endpoint also does not refuse while a workflow is running: a preview
    // payload is editor state, not configuration.
    await apiFetch(`${API_BASE}/sources/${source.id}/sample`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ sample: JSON.stringify(sampleMsg) }),
      silent: opts.silent,
    });

    await queryClient.invalidateQueries({ queryKey: ['sources'] });
    return sampleMsg;
  }, [queryClient]);

  // Refresh fetches a fresh sample for the source feeding the selected node,
  // then runs the whole workflow on it. Every node reads what the node before
  // it emitted in that run, and each node's Live Preview re-runs whenever the
  // payload it reads changes — so one click carries the new sample through the
  // field list and the preview of every node downstream, one after another.
  const handleRefreshFields = useCallback(async () => {
    const { nodes, edges, selectedNode } = useWorkflowStore.getState();

    // The source on the selected node's own branch. This used to be
    // `nodes.find(n => n.type === 'source')` — the first source anywhere in the
    // workflow — so refreshing a node on the second branch of a two-source
    // workflow pulled the first branch's columns.
    const sourceData = selectedNode
      ? resolveSampleSource(selectedNode.id, nodes, edges, sourcesData)
      : null;
    const sourceName = sourceData?.name || sourceData?.id;
    const id = 'refresh-fields';

    setRefreshing(true);
    notifications.show({
      id,
      title: 'Refreshing fields',
      message: sourceData
        ? `Fetching a fresh sample from ${sourceName}…`
        : 'Running the workflow on the samples it already has…',
      loading: true,
      autoClose: false,
      withCloseButton: false,
    });

    const report = (color: string, title: string, message: string, autoClose: number) =>
      notifications.update({ id, color, title, message, loading: false, autoClose, withCloseButton: true });

    try {
      // Captured quietly: a failure is reported in this one notification, with
      // its reason, rather than as a second toast.
      let fresh: { sourceId: string; sample: any } | undefined;
      let captureError: string | null = null;
      if (sourceData) {
        try {
          fresh = { sourceId: sourceData.id, sample: await captureSample(sourceData, { silent: true }) };
        } catch (e) {
          captureError = errorMessage(e) || 'the source did not answer';
        }
      }

      const { nodes: current, nodeSamples } = useWorkflowStore.getState();
      const inputs = simulationInputs(current, sourcesData, nodeSamples, fresh);

      // Every field list reads the last simulation before anything else, and a
      // new sample means that simulation ran on an input that no longer exists.
      // Dropped, each node falls back to the sample just stored if the run below
      // fails; kept, the old results pinned every node to the old fields.
      if (fresh) setTestResults(null);

      if (Object.keys(inputs).length === 0) {
        report(
          'orange',
          'No sample to preview',
          captureError
            ? `Could not fetch a sample from ${sourceName}: ${captureError}`
            : 'No source in this workflow has a sample yet. Open the source and run Test Connection.',
          6000,
        );
        return;
      }

      // Whether the refreshed source's own branch has anything to run on: a
      // stored sample or lastSample when the fetch failed, the new one when not.
      const branchSeeded = !sourceData || current.some(
        (n) => n.type === 'source' && (n.data as any)?.ref_id === sourceData.id && inputs[n.id] !== undefined
      );

      try {
        // Partial: a workflow is missing its sink exactly while its nodes are
        // being set up, and the Test button's rule — refuse anything that could
        // not run — would stop the new sample at the first node.
        const steps = await runSimulationAsync({ inputs, partial: true, quiet: true });
        const outcome = refreshOutcome({
          sourceName,
          sampled: fresh !== undefined,
          captureError,
          branchSeeded,
          failures: previewFailures(steps, current),
        });
        report(outcome.color, outcome.title, outcome.message, outcome.autoClose);
      } catch (e) {
        report(
          'orange',
          fresh ? 'Sample refreshed, but the workflow preview failed' : 'The workflow preview failed',
          errorMessage(e) || 'The preview did not run.',
          8000,
        );
      }
    } finally {
      setRefreshing(false);
    }
  }, [sourcesData, captureSample, runSimulationAsync, setTestResults]);

  const handleSave = useCallback(() => {
    if (!isNew && active) {
      setSaveConfirmOpened(true);
    } else {
      saveMutation.mutate();
    }
  }, [isNew, active, saveMutation, setSaveConfirmOpened]);

  const handleInlineSave = (updatedData: Partial<Source | Sink> | null | undefined) => {
    if (!selectedNode) return;
    // Cancel is delivered via onCancel, not as a null save. Historically it
    // arrived here as null and `updatedData.name` threw, so the settings modal
    // never closed and the Cancel button appeared dead. Treat a missing payload
    // as "nothing to persist" instead of crashing the click handler.
    if (updatedData == null) {
      setSettingsOpened(false);
      setSelectedNode(null);
      return;
    }
    // The node names the connection; it does not carry a copy of it. Spreading
    // the saved source or sink here put its config, password included, into
    // every workflow that used it.
    updateNodeConfig(selectedNode.id, {
       label: (updatedData as any).name || selectedNode.data.label,
       ref_id: (updatedData as any).id,
       ...((updatedData as any).type ? { type: (updatedData as any).type } : {}),
    });
    setSettingsOpened(false);
    setSelectedNode(null);
    queryClient.invalidateQueries({ queryKey: ['sources'] });
    queryClient.invalidateQueries({ queryKey: ['sinks'] });
    // Auto-save workflow when a node configuration is saved to ensure state is
    // consistent. The operator is mid-build, so stay in the editor.
    saveMutation.mutate({ stay: true });
  };

  return {
    testMutation,
    saveMutation,
    toggleMutation,
    rebuildMutation,
    handleTest,
    captureSample,
    handleRefreshFields,
    isRefreshing: refreshing,
    handleSave,
    handleInlineSave
  };
}

/** The move report a save under another vhost answers with, if any. */
/**
 * PUT of an existing flow. A move the server refuses for a list of reasons is
 * shown as that list, one row each, instead of one long toast; any other
 * failure is reported as apiFetch reports it.
 */
export async function saveExisting(url: string, payload: unknown): Promise<Response> {
  try {
    return await apiFetch(url, { method: 'PUT', body: JSON.stringify(payload), silent: true });
  } catch (err) {
    const plan = refusedMove(err);
    if (plan) {
      useVHostMoveStore.getState().setRefused(plan);
    } else if (err instanceof Error && (err as { status?: number }).status) {
      notifications.show({ title: 'Request Failed', message: err.message, color: 'red', autoClose: 5000 });
    } else {
      throw err;
    }
    (err as { notified?: boolean }).notified = true;
    throw err;
  }
}

/** The id the server gave a workflow it just created, or null. */
async function createdId(res: unknown): Promise<string | null> {
  if (!(res instanceof Response)) return null;
  try {
    const body = await res.clone().json();
    return typeof body?.id === 'string' && body.id ? body.id : null;
  } catch {
    return null;
  }
}

async function movedConnections(res: unknown): Promise<MovePlan | null> {
  if (!(res instanceof Response)) return null;
  try {
    const body = await res.clone().json();
    return body?.vhost_move ?? null;
  } catch {
    return null;
  }
}
