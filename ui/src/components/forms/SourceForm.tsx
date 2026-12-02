import { Group, Stack, Alert, Text, Modal, ActionIcon, Tooltip, List } from '@mantine/core';
import { connectionVHostChoices } from '@/lib/vhostChoices';
import { useNavigate } from '@tanstack/react-router';
import { useVHost } from '@/context/VHostContext';
import { SecretNamesContext } from '@/components/shared/TemplateField';
import { useVHostSecretNames } from '@/lib/vhostSecrets';
import { useSourceForm } from '@/hooks/useSourceForm';
import type { Source, VHost } from '@/types';
import { SourceWizard } from './SourceWizard';
import { SnapshotModal } from '../workflow/Source/SnapshotModal';
import { CDCReuseModal } from '../workflow/Source/CDCReuseModal';
import { SourceSetupInstructions } from '../workflow/Source/SourceSetupInstructions';
import { IconAlertCircle, IconExternalLink } from '@tabler/icons-react';
import { useSuspenseQueries } from '@tanstack/react-query';
import { apiFetch } from '@/api';
import { getSessionRole } from '@/auth/session';

const API_BASE = '/api';

/** Reference lists degrade to empty rather than failing the whole form. */
async function fetchList(url: string): Promise<{ data: any[]; total: number }> {
  const res = await apiFetch(url);
  if (res.ok) return res.json();
  return { data: [], total: 0 };
}

export const SOURCE_TYPES = [
  { value: 'postgres', label: 'PostgreSQL' , group: 'Databases' },
  { value: 'mysql', label: 'MySQL' , group: 'Databases' },
  { value: 'mariadb', label: 'MariaDB' , group: 'Databases' },
  { value: 'mssql', label: 'SQL Server' , group: 'Databases' },
  { value: 'oracle', label: 'Oracle' , group: 'Databases' },
  { value: 'mongodb', label: 'MongoDB' , group: 'Databases' },
  { value: 'cassandra', label: 'Cassandra' , group: 'Databases' },
  { value: 'sqlite', label: 'SQLite' , group: 'Databases' },
  { value: 'clickhouse', label: 'ClickHouse' , group: 'Databases' },
  { value: 'yugabyte', label: 'YugabyteDB' , group: 'Databases' },
  { value: 'db2', label: 'IBM DB2' , group: 'Databases' },
  { value: 'scylladb', label: 'ScyllaDB' , group: 'Databases' },
  { value: 'eventstore', label: 'Event Store' , group: 'Databases' },
  { value: 'batch_sql', label: 'Batch SQL' , group: 'Databases' },
  { value: 'kafka', label: 'Kafka' , group: 'Messaging & Streams' },
  { value: 'nats', label: 'NATS' , group: 'Messaging & Streams' },
  { value: 'rabbitmq', label: 'RabbitMQ Stream' , group: 'Messaging & Streams' },
  { value: 'rabbitmq_queue', label: 'RabbitMQ Queue' , group: 'Messaging & Streams' },
  { value: 'redis', label: 'Redis Stream' , group: 'Messaging & Streams' },
  { value: 'discord', label: 'Discord' , group: 'Social Media' },
  { value: 'slack', label: 'Slack' , group: 'Social Media' },
  { value: 'twitter', label: 'Twitter (X)' , group: 'Social Media' },
  { value: 'facebook', label: 'Facebook' , group: 'Social Media' },
  { value: 'instagram', label: 'Instagram' , group: 'Social Media' },
  { value: 'linkedin', label: 'LinkedIn' , group: 'Social Media' },
  { value: 'tiktok', label: 'TikTok' , group: 'Social Media' },
  { value: 'sap', label: 'SAP OData' , group: 'Enterprise' },
  { value: 'dynamics365', label: 'Dynamics 365' , group: 'Enterprise' },
  { value: 'mainframe', label: 'Mainframe' , group: 'Enterprise' },
  { value: 'agent', label: 'Agent (devices on USB, serial or the LAN)' , group: 'Devices' },
  { value: 'zkteco_adms', label: 'ZKTeco clock (ADMS push)' , group: 'Devices' },
  { value: 'webhook', label: 'Webhook' , group: 'APIs & Triggers' },
  { value: 'chat', label: 'Chat (web widget, Slack, Telegram)' , group: 'APIs & Triggers' },
  { value: 'metis', label: 'Metis (BPMN Workflow)' , group: 'APIs & Triggers' },
  { value: 'metis_task', label: 'Metis External Task (BPMN step)' , group: 'APIs & Triggers' },
  { value: 'form', label: 'Form Submission' , group: 'APIs & Triggers' },
  { value: 'cron', label: 'Cron / Schedule' , group: 'APIs & Triggers' },
  { value: 'file', label: 'File / FTP / S3' , group: 'Files & Storage' },
  { value: 'excel', label: 'Excel (.xlsx)' , group: 'Files & Storage' },
  { value: 'googlesheets', label: 'Google Sheets' , group: 'Files & Storage' },
  { value: 'googleanalytics', label: 'Google Analytics' , group: 'APIs & Triggers' },
  { value: 'firebase', label: 'Firebase' , group: 'APIs & Triggers' },
  { value: 'http', label: 'HTTP Polling' , group: 'APIs & Triggers' },
  { value: 'graphql', label: 'GraphQL' , group: 'APIs & Triggers' },
  { value: 'grpc', label: 'gRPC' , group: 'APIs & Triggers' },
  { value: 'websocket', label: 'WebSocket' , group: 'Messaging & Streams' },
];

interface SourceFormProps {
  initialData?: Source;
  isEditing?: boolean;
  embedded?: boolean;
  onSave?: (data: any) => void;
  /**
   * Dismiss without saving. Embedded hosts (the workflow editor drawer and the
   * node settings modal) must supply this — Cancel used to be expressed as
   * `onSave(null)`, which the editor's inline-save handler dereferenced and
   * threw on, leaving the button dead. Cancel is its own signal now.
   */
  onCancel?: () => void;
  vhost?: string;
  workerID?: string;
  onRefreshFields?: () => void;
  isRefreshing?: boolean;
  onRunSimulation?: (input?: any) => void;
}

export function SourceForm({
    initialData,
    isEditing = false,
    embedded = false,
    onSave,
    onCancel,
    vhost,
    workerID,
    onRefreshFields,
    isRefreshing,
    onRunSimulation
}: SourceFormProps) {
  const { availableVHosts } = useVHost();
  const role = getSessionRole();
  const navigate = useNavigate();

  const {
    source,
    testResult,
    preflight,
    setTestResult,
    discoveredDatabases,
    discoveredTables,
    isFetchingDBs,
    isFetchingTables,
    uploading,
    showSetup,
    setShowSetup,
    cdcReusePrompt,
    setCdcReusePrompt,
    selectedSnapshotTables,
    setSelectedSnapshotTables,
    snapshotModalOpened,
    setSnapshotModalOpened,
    hasActiveReferencingWorkflow,
    referencingWorkflows,
    snapshotMutation,
    testMutation,
    submitMutation,
    fetchSample,
    handleFileUpload,
    fetchDatabases,
    fetchTables,
    handleSourceChange,
    updateConfig
  } = useSourceForm({
    initialData,
    isEditing,
    embedded,
    onSave,
    vhost,
    workerID
  });
  // The vhost whose secrets this source's settings can reference.
  const secretNames = useVHostSecretNames(source.vhost || vhost);

  // One suspend, three requests in parallel.
  //
  // These were three separate useSuspenseQuery calls. A suspense query throws on
  // its first miss, so the component unmounted before reaching the second — the
  // three ran strictly in sequence, and opening the edit page cost four serial
  // round-trips (the source itself, then these) with the route's full-viewport
  // spinner covering the nav the whole time. useSuspenseQueries issues them
  // together and suspends once.
  const [vhostsResponse, workersResponse, sourcesResponse, workspacesResponse] = useSuspenseQueries({
    queries: [
      { queryKey: ['vhosts'], queryFn: () => fetchList(`${API_BASE}/vhosts`) },
      { queryKey: ['workers'], queryFn: () => fetchList(`${API_BASE}/workers`) },
      { queryKey: ['sources'], queryFn: () => fetchList(`${API_BASE}/sources`) },
      // Joins the same batch rather than suspending separately, for the reason
      // above. /api/workspaces answers a bare array, not {data,total}.
      {
        queryKey: ['workspaces'],
        queryFn: async () => {
          const res = await apiFetch(`${API_BASE}/workspaces`);
          if (!res.ok) return [];
          return res.json();
        },
      },
    ],
  });

  const vhosts = vhostsResponse.data?.data || [];
  const workers = workersResponse.data?.data || [];
  const allSources = sourcesResponse.data?.data || [];
  const workspaces = Array.isArray(workspacesResponse.data) ? workspacesResponse.data : [];

  const availableVHostsList: string[] = connectionVHostChoices(role, vhosts as VHost[], availableVHosts || []);

  const useCDCChecked = source.config?.use_cdc !== 'false';

  return (
    <Stack gap="md">
      {hasActiveReferencingWorkflow && (
        <Alert 
          icon={<IconAlertCircle size="1.2rem" />} 
          title="Source in Use" 
          color="orange" 
          variant="light"
        >
          <Stack gap="xs">
            <Text size="sm" fw={500}>
              This source is currently used by {referencingWorkflows.filter(w => w.active).length} active workflow(s).
            </Text>
            <Text size="xs">
              To prevent data inconsistency or connection errors, you must stop the following workflows before making changes:
            </Text>
            <List size="xs" withPadding>
              {referencingWorkflows.filter(w => w.active).map(wf => (
                <List.Item key={wf.id}>
                  <Group gap={4}>
                    <Text size="xs" fw={600}>{wf.name}</Text>
                    <Tooltip label="View Workflow">
                      <ActionIcon aria-label="View Workflow" 
                        variant="subtle" 
                        size="xs" 
                        onClick={() => window.open(`/workflows/${wf.id}`, '_blank')}
                      >
                        <IconExternalLink size="0.8rem" />
                      </ActionIcon>
                    </Tooltip>
                  </Group>
                </List.Item>
              ))}
            </List>
          </Stack>
        </Alert>
      )}

      {/* Every setting below can insert a secret of this vhost. */}
      <SecretNamesContext.Provider value={secretNames}>
        <SourceWizard 
          source={source}
          isEditing={isEditing}
          embedded={embedded}
          availableVHostsList={availableVHostsList}
          workspaces={workspaces}
          workers={workers}
          sourceTypes={SOURCE_TYPES}
          testMutation={testMutation}
          submitMutation={submitMutation}
          testResult={testResult}
          preflight={preflight}
          setTestResult={setTestResult}
          updateConfig={updateConfig}
          handleSourceChange={handleSourceChange}
          onCancel={() => {
            if (onCancel) { onCancel(); return; }
            // Never fall back to onSave(null): the save path treats its argument
            // as a real config and corrupts (or crashes on) the node.
            if (!embedded) navigate({ to: '/sources' });
          }}
          discoveredTables={discoveredTables}
          discoveredDatabases={discoveredDatabases}
          isFetchingTables={isFetchingTables}
          isFetchingDBs={isFetchingDBs}
          fetchTables={fetchTables}
          fetchDatabases={fetchDatabases}
          handleFileUpload={handleFileUpload}
          uploading={uploading}
          allSources={allSources}
          setShowSetup={setShowSetup}
          onRefreshFields={onRefreshFields}
          isRefreshing={isRefreshing}
          onRunSimulation={onRunSimulation}
        />
      </SecretNamesContext.Provider>

      <Modal 
        opened={showSetup} 
        onClose={() => setShowSetup(false)} 
        title={<Text fw={600}>{`${source.type.toUpperCase()} Setup Instructions`}</Text>}
        size="lg"
        radius="md"
        withCloseButton
      >
        <SourceSetupInstructions 
          sourceType={source.type} 
          useCDCChecked={useCDCChecked} 
          config={source.config} 
          updateConfig={updateConfig} 
        />
      </Modal>

      <SnapshotModal 
        opened={snapshotModalOpened}
        onClose={() => setSnapshotModalOpened(false)}
        source={source as any}
        selectedSnapshotTables={selectedSnapshotTables}
        setSelectedSnapshotTables={setSelectedSnapshotTables}
        snapshotMutation={snapshotMutation}
      />

      <CDCReuseModal 
        cdcReusePrompt={cdcReusePrompt}
        onClose={() => setCdcReusePrompt(null)}
        onAccept={() => {
          setCdcReusePrompt(null);
          setTestResult({ status: 'ok', message: 'Using existing slot/publication.' });
          fetchSample(source);
        }}
      />
    </Stack>
  );
}
