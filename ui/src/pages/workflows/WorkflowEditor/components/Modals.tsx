import { 
  Alert, Button, Group, Modal, Stack, Text, ScrollArea, Badge, Loader, TextInput, ThemeIcon, Code, Box, Tooltip
} from '@mantine/core';
import { useShallow } from 'zustand/react/shallow';
import { useWorkflowStore } from '@/pages/workflows/WorkflowEditor/store/useWorkflowStore';
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useParams } from '@tanstack/react-router';
import { apiFetch } from '../../../../api';
import { ComplianceReportModal } from '../../ComplianceReportModal';
import { SampleInspector } from './SampleInspector';
import { SimulationInputModal } from '../simulation/SimulationInputModal';
import { formatDateTime } from '../../../../utils/dateUtils';
import { formatDuration } from '@/lib/executions';
import { IconAlertCircle, IconCircleCheck, IconCircleX, IconClock, IconInfoCircle, IconSearch, IconTimeline } from '@tabler/icons-react';
interface ModalsProps {
  onRunSimulation: (input?: any) => void;
  isTesting: boolean;
}

export function Modals({ onRunSimulation, isTesting }: ModalsProps) {
  const { id: workflowID } = useParams({ strict: false }) as any;
  const { 
    traceInspectorOpened, traceMessageID,
    complianceReportOpened,
    setTraceInspectorOpened,
    setComplianceReportOpened,
    nodes
  } = useWorkflowStore(useShallow(state => ({
    traceInspectorOpened: state.traceInspectorOpened,
    traceMessageID: state.traceMessageID,
    complianceReportOpened: state.complianceReportOpened,
    setTraceInspectorOpened: state.setTraceInspectorOpened,
    setComplianceReportOpened: state.setComplianceReportOpened,
    nodes: state.nodes
  })));

  // Trace Inspector state
  const [searchID, setSearchID] = useState(traceMessageID);
  // The trace being asked for: the message the inspector was opened on, or
  // what was searched. `n` makes a repeated search of the same id ask again.
  const [requested, setRequested] = useState({ id: traceMessageID, n: 0 });

  // Follow the message the inspector is opened on, during render rather than
  // in an effect, so the previous message's id is never painted.
  const [openedOn, setOpenedOn] = useState(traceMessageID);
  if (traceMessageID !== openedOn) {
    setOpenedOn(traceMessageID);
    setSearchID(traceMessageID);
    setRequested({ id: traceMessageID, n: 0 });
  }

  const fetchTrace = (msgID: string) => setRequested((r) => ({ id: msgID, n: r.n + 1 }));

  // Loaded through the query cache: it asks again each time the inspector
  // opens, and closing it cancels a request still in flight.
  const traceQuery = useQuery<any>({
    queryKey: ['trace', workflowID, requested.id, requested.n],
    enabled: traceInspectorOpened && !!requested.id && !!workflowID,
    staleTime: 0,
    retry: false,
    queryFn: async ({ signal }) => {
      // Extract real ID if it's in format "message_id: ID, payload_len: ..."
      let targetID = requested.id;
      if (targetID.includes('message_id: ')) {
        const match = targetID.match(/message_id: ([^,]+)/);
        if (match) targetID = match[1].trim();
      }
      // Use query parameter for msgID to avoid issues with slashes in IDs (e.g. Postgres LSNs)
      const res = await apiFetch(`/api/workflows/${workflowID}/traces/?message_id=${encodeURIComponent(targetID || '')}`, { signal });
      if (!res.ok) {
        const err = await res.json();
        throw new Error(err.error || 'Trace not found');
      }
      return res.json();
    },
  });
  const isLoadingTrace = traceQuery.isFetching;
  const traceError = traceQuery.error ? (traceQuery.error as Error).message : null;
  const traceData = traceQuery.isError ? null : (traceQuery.data ?? null);

  return (
    <>
    <SimulationInputModal onRun={onRunSimulation} isTesting={isTesting} />

    <Modal
      opened={traceInspectorOpened}
      onClose={() => setTraceInspectorOpened(false)}
      title={
        <Group gap="xs">
          <IconTimeline size="1.2rem" color="var(--mantine-color-blue-6)" />
          <Text fw={700}>Message Trace Inspector</Text>
        </Group>
      }
      size="xl"
    >
      <Stack gap="md">
        <TextInput 
          label="Message ID"
          placeholder="Enter Message ID to trace..."
          value={searchID}
          onChange={(e) => setSearchID(e.currentTarget.value)}
          rightSection={
            <Button size="compact-xs" variant="subtle" onClick={() => fetchTrace(searchID)}>
              <IconSearch size="1rem" />
            </Button>
          }
        />

        {traceError && (
          <Alert icon={<IconAlertCircle size="1rem" />} color="red">
            {traceError}
          </Alert>
        )}

        {isLoadingTrace ? (
          <Group justify="center" py="xl"><Loader size="md" /><Text>Loading trace data...</Text></Group>
        ) : traceData ? (
          <Stack gap="sm">
            <Group justify="space-between">
               <Text size="sm">Trace for: <Code>{traceData.message_id}</Code></Text>
               <Badge leftSection={<IconClock size="0.8rem" />} variant="light">
                  {formatDateTime(traceData.created_at)}
               </Badge>
            </Group>

            <ScrollArea h={400} offsetScrollbars>
               <Stack gap="xs" p="xs">
                  {traceData.steps?.map((step: any, idx: number) => (
                    <Box key={idx} style={{ 
                      borderLeft: '2px solid var(--mantine-color-blue-2)', 
                      paddingLeft: '1rem',
                      position: 'relative'
                    }}>
                      <ThemeIcon 
                        variant="filled" 
                        size="sm" 
                        radius="xl" 
                        color={step.error ? "red" : "blue"}
                        style={{ position: 'absolute', left: '-11px', top: '0' }}
                      >
                        {step.error ? <IconCircleX size="0.8rem" /> : <IconCircleCheck size="0.8rem" />}
                      </ThemeIcon>
                      
                      <Group justify="space-between" align="center">
                        {(() => {
                          const node = Array.isArray(nodes) ? nodes.find((n: any) => n.id === step.node_id) : null;
                          const type = (node?.type as string | undefined) || undefined;
                          const label = (node?.data?.label as string | undefined) || (node?.data?.name as string | undefined);
                          const subType = (node?.data?.transType as string | undefined) || (node?.data?.type as string | undefined);
                          const cap = (s?: string) => s ? s.charAt(0).toUpperCase() + s.slice(1) : undefined;
                          const shortId = (id: string) => id.length > 18 ? `${id.slice(0, 10)}…${id.slice(-4)}` : id;
                          return (
                            <Group gap="xs" wrap="nowrap">
                              {type && <Badge size="xs" variant="light">{cap(type)}</Badge>}
                              <Text fw={600} size="sm">{label || 'Unknown node'}</Text>
                              {subType && (
                                <Badge size="xs" variant="outline" color="gray">{subType}</Badge>
                              )}
                              <Tooltip label={step.node_id} withArrow>
                                <Code fz="xs" c="dimmed">{shortId(step.node_id)}</Code>
                              </Tooltip>
                            </Group>
                          );
                        })()}
                        <Text size="xs" c="dimmed">{formatDuration(step.duration_ms || Math.round(step.duration / 1000000))}</Text>
                      </Group>
                      
                      {step.error && (
                        <Text size="xs" c="red" mt={4}>Error: {step.error}</Text>
                      )}
                      
                      {step.data && (
                        <Box mt="xs">
                          <Text size="xs" fw={500} mb={4}>Output Data:</Text>
                          <ScrollArea h={100} offsetScrollbars type="auto">
                            <Code block>{JSON.stringify(step.data, null, 2)}</Code>
                          </ScrollArea>
                        </Box>
                      )}
                    </Box>
                  ))}
               </Stack>
            </ScrollArea>
          </Stack>
        ) : (
          <Alert color="gray" icon={<IconInfoCircle size="1rem" />}>
            Enter a Message ID above to visualize its journey through the workflow.
          </Alert>
        )}

        <Group justify="flex-end">
          <Button onClick={() => setTraceInspectorOpened(false)}>Close</Button>
        </Group>
      </Stack>
    </Modal>
      <SampleInspector />

      <ComplianceReportModal workflowId={workflowID} opened={complianceReportOpened} onClose={() => setComplianceReportOpened(false)} />
    </>
  );
}


