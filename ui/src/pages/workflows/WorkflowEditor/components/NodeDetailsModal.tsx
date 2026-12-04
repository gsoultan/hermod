import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { apiFetch } from '@/api';
import type { Source, Sink } from '@/types';
import { useWorkflowStore } from '../store/useWorkflowStore';
import { useNodeContext } from '../hooks/useNodeContext';
import { WorkflowNodeSettingsModal } from './WorkflowNodeSettingsModal';

const noop = () => {};

interface NodeDetailsModalProps {
  /** The step to show, or null for none. */
  nodeId: string | null;
  onClose: () => void;
  /** The vhost's connections, already read by the page for their samples. */
  sources?: Source[];
  vhost?: string;
}

/**
 * A step's settings on the read-only flow view: the editor's settings, with
 * every field disabled and nothing that saves or removes the step. Any role
 * may open it; changing a step is the editor's, and the server's rule.
 */
export function NodeDetailsModal({ nodeId, onClose, sources = [], vhost = '' }: NodeDetailsModalProps) {
  const node = useWorkflowStore((s) => (nodeId ? s.nodes.find((n) => n.id === nodeId) ?? null : null));
  const testResults = useWorkflowStore((s) => s.testResults);

  const { data: sinks } = useQuery({
    queryKey: ['sinks', vhost],
    queryFn: async () => {
      const vhostParam = (vhost && vhost !== 'all') ? `?vhost=${vhost}` : '';
      return (await apiFetch(`/api/sinks${vhostParam}`)).json();
    },
    enabled: node?.type === 'sink',
  });
  const sinkList: Sink[] = useMemo(() => sinks?.data || [], [sinks]);

  const nodeData = useMemo(() => {
    if (!node) return null;
    const ref = (node.data as any)?.ref_id;
    if (node.type === 'source') return sources.find((s) => s.id === ref);
    if (node.type === 'sink') return sinkList.find((s) => s.id === ref);
    return null;
  }, [node, sources, sinkList]);

  const { incomingPayload, availableFields, sinkSchema, upstreamSource, inputSkipped } =
    useNodeContext(node, testResults, sources, sinkList);

  return (
    <WorkflowNodeSettingsModal
      readOnly
      opened={node != null}
      onClose={onClose}
      selectedNode={node}
      selectedNodeData={nodeData}
      handleInlineSave={noop}
      handleTest={noop}
      handleRefreshFields={async () => {}}
      isRefreshing={false}
      vhost={vhost}
      workerID=""
      availableFields={availableFields}
      incomingPayload={incomingPayload}
      inputSkipped={inputSkipped}
      sources={sources}
      sinks={sinkList}
      upstreamSource={upstreamSource}
      setSettingsOpened={(open) => { if (!open) onClose(); }}
      updateNodeConfig={noop}
      deleteNode={noop}
      sinkSchema={sinkSchema}
    />
  );
}
