import type { ReactNode } from 'react';
import { lazy } from 'react';
import { connectionVHostChoices } from '@/lib/vhostChoices';
import { Stack, Alert, Text, Group, ActionIcon, Tooltip, List } from '@mantine/core';
import { useVHost } from '@/context/VHostContext';
import { SecretNamesContext } from '@/components/shared/TemplateField';
import { useVHostSecretNames } from '@/lib/vhostSecrets';
import { useNavigate } from '@tanstack/react-router';
import type { Sink } from '@/types';
import { IconAlertCircle, IconExternalLink } from '@tabler/icons-react';
import { useQuery } from '@tanstack/react-query';
import { apiFetch } from '@/api';
import { useSinkForm } from '@/hooks/useSinkForm';
import { SinkWizard } from './SinkWizard';
import { getSessionRole } from '@/auth/session';

// Lazy load config components
const PostgresSinkConfig = lazy(() => import('../workflow/Sink/PostgresSinkConfig').then(m => ({ default: m.PostgresSinkConfig })));
const DatabaseSinkConfig = lazy(() => import('../workflow/Sink/DatabaseSinkConfig').then(m => ({ default: m.DatabaseSinkConfig })));
const QueueSinkConfig = lazy(() => import('../workflow/Sink/QueueSinkConfig').then(m => ({ default: m.QueueSinkConfig })));
const FTPSinkConfig = lazy(() => import('../workflow/Sink/FTPSinkConfig').then(m => ({ default: m.FTPSinkConfig })));
const GoogleSheetsSinkConfig = lazy(() => import('../workflow/Sink/GoogleSheetsSinkConfig').then(m => ({ default: m.GoogleSheetsSinkConfig })));
const SMTPSinkConfig = lazy(() => import('../workflow/Sink/SMTPSinkConfig').then(m => ({ default: m.SMTPSinkConfig })));
const SSESinkConfig = lazy(() => import('../workflow/Sink/SSESinkConfig').then(m => ({ default: m.SSESinkConfig })));
const ElasticsearchSinkConfig = lazy(() => import('../workflow/Sink/ElasticsearchSinkConfig').then(m => ({ default: m.ElasticsearchSinkConfig })));
const SnowflakeSinkConfig = lazy(() => import('../workflow/Sink/SnowflakeSinkConfig').then(m => ({ default: m.SnowflakeSinkConfig })));
const SalesforceSinkConfig = lazy(() => import('../workflow/Sink/SalesforceSinkConfig').then(m => ({ default: m.SalesforceSinkConfig })));
const ServiceNowSinkConfig = lazy(() => import('../workflow/Sink/ServiceNowSinkConfig').then(m => ({ default: m.ServiceNowSinkConfig })));
const PineconeSinkConfig = lazy(() => import('../workflow/Sink/PineconeSinkConfig').then(m => ({ default: m.PineconeSinkConfig })));
const MilvusSinkConfig = lazy(() => import('../workflow/Sink/MilvusSinkConfig').then(m => ({ default: m.MilvusSinkConfig })));
const PgvectorSinkConfig = lazy(() => import('../workflow/Sink/PgvectorSinkConfig').then(m => ({ default: m.PgvectorSinkConfig })));
const FailoverSinkConfig = lazy(() => import('../workflow/Sink/FailoverSinkConfig').then(m => ({ default: m.FailoverSinkConfig })));
const TxSqlSinkConfig = lazy(() => import('../workflow/Sink/TxSqlSinkConfig').then(m => ({ default: m.TxSqlSinkConfig })));
const TxGroupSinkConfig = lazy(() => import('../workflow/Sink/TxGroupSinkConfig').then(m => ({ default: m.TxGroupSinkConfig })));
const SapSinkConfig = lazy(() => import('../workflow/Sink/SapSinkConfig').then(m => ({ default: m.SapSinkConfig })));
const Dynamics365SinkConfig = lazy(() => import('../workflow/Sink/Dynamics365SinkConfig').then(m => ({ default: m.Dynamics365SinkConfig })));
const S3SinkConfig = lazy(() => import('../workflow/Sink/S3SinkConfig'));
const S3ParquetSinkConfig = lazy(() => import('../workflow/Sink/S3ParquetSinkConfig'));
const NotificationSinkConfig = lazy(() => import('../workflow/Sink/NotificationSinkConfig').then(m => ({ default: m.NotificationSinkConfig })));
const HttpSinkConfig = lazy(() => import('../workflow/Sink/HttpSinkConfig').then(m => ({ default: m.HttpSinkConfig })));
const WebSocketSinkConfig = lazy(() => import('../workflow/Sink/WebSocketSinkConfig').then(m => ({ default: m.WebSocketSinkConfig })));
const MqttSinkConfig = lazy(() => import('../workflow/Sink/MqttSinkConfig').then(m => ({ default: m.MqttSinkConfig })));
const FileSinkConfig = lazy(() => import('../workflow/Sink/FileSinkConfig').then(m => ({ default: m.FileSinkConfig })));
const StdoutSinkConfig = lazy(() => import('../workflow/Sink/StdoutSinkConfig').then(m => ({ default: m.StdoutSinkConfig })));
const EventStoreSinkConfig = lazy(() => import('../workflow/Sink/EventStoreSinkConfig').then(m => ({ default: m.EventStoreSinkConfig })));
const SocialSinkConfig = lazy(() => import('../workflow/Sink/SocialSinkConfig').then(m => ({ default: m.SocialSinkConfig })));
const PanmailSinkConfig = lazy(() => import('../workflow/Sink/PanmailSinkConfig').then(m => ({ default: m.PanmailSinkConfig })));
const AgentSinkConfig = lazy(() => import('../workflow/Sink/AgentSinkConfig').then(m => ({ default: m.AgentSinkConfig })));
const MetisSinkConfig = lazy(() => import('../workflow/Sink/MetisSinkConfig').then(m => ({ default: m.MetisSinkConfig })));
const FcmSinkConfig = lazy(() => import('../workflow/Sink/FcmSinkConfig').then(m => ({ default: m.FcmSinkConfig })));
const RedisSetSinkConfig = lazy(() => import('../workflow/Sink/RedisSetSinkConfig').then(m => ({ default: m.RedisSetSinkConfig })));
const MLDatasetSinkConfig = lazy(() => import('../workflow/Sink/MLDatasetSinkConfig').then(m => ({ default: m.MLDatasetSinkConfig })));

export const SINK_TYPES = [
  { value: 'postgres', label: 'PostgreSQL' , group: 'Databases' },
  { value: 'mysql', label: 'MySQL' , group: 'Databases' },
  { value: 'mariadb', label: 'MariaDB' , group: 'Databases' },
  { value: 'mssql', label: 'SQL Server' , group: 'Databases' },
  { value: 'oracle', label: 'Oracle' , group: 'Databases' },
  { value: 'mongodb', label: 'MongoDB' , group: 'Databases' },
  { value: 'sqlite', label: 'SQLite' , group: 'Databases' },
  { value: 'clickhouse', label: 'ClickHouse' , group: 'Databases' },
  { value: 'salesforce', label: 'Salesforce' , group: 'Enterprise' },
  { value: 'servicenow', label: 'ServiceNow' , group: 'Enterprise' },
  { value: 'elasticsearch', label: 'Elasticsearch' , group: 'Databases' },
  { value: 'yugabyte', label: 'YugabyteDB' , group: 'Databases' },
  { value: 'snowflake', label: 'Snowflake' , group: 'Databases' },
  { value: 'sap', label: 'SAP' , group: 'Enterprise' },
  { value: 'dynamics365', label: 'Dynamics 365' , group: 'Enterprise' },
  { value: 'eventstore', label: 'Event Store' , group: 'Databases' },
  { value: 'pgvector', label: 'Pgvector' , group: 'Databases' },
  { value: 'pinecone', label: 'Pinecone' , group: 'Databases' },
  { value: 'milvus', label: 'Milvus' , group: 'Databases' },
  { value: 'ml_dataset', label: 'Collect Dataset (ML)' , group: 'Files & Storage' },
  { value: 'kafka', label: 'Kafka' , group: 'Messaging & Streams' },
  { value: 'mqtt', label: 'MQTT' , group: 'Messaging & Streams' },
  { value: 'nats', label: 'NATS' , group: 'Messaging & Streams' },
  { value: 'rabbitmq', label: 'RabbitMQ Stream' , group: 'Messaging & Streams' },
  { value: 'rabbitmq_queue', label: 'RabbitMQ Queue / Exchange' , group: 'Messaging & Streams' },
  { value: 'redis', label: 'Redis Stream' , group: 'Messaging & Streams' },
  { value: 'redis_set', label: 'Redis Set (key/value)' , group: 'Messaging & Streams' },
  { value: 'pubsub', label: 'Google Pub/Sub' , group: 'Messaging & Streams' },
  { value: 'kinesis', label: 'AWS Kinesis' , group: 'Messaging & Streams' },
  { value: 'pulsar', label: 'Apache Pulsar' , group: 'Messaging & Streams' },
  { value: 'agent', label: 'Agent device (send a command)' , group: 'Devices' },
  { value: 'http', label: 'API / Webhook' , group: 'APIs & Triggers' },
  { value: 'smtp', label: 'SMTP (Email)' , group: 'APIs & Triggers' },
  { value: 'panmail', label: 'Panmail (Email Gateway)' , group: 'APIs & Triggers' },
  { value: 'metis', label: 'Metis (BPMN Workflow)' , group: 'APIs & Triggers' },
  { value: 'telegram', label: 'Telegram' , group: 'Social Media' },
  { value: 'fcm', label: 'Firebase (FCM)' , group: 'APIs & Triggers' },
  { value: 'file', label: 'File' , group: 'Files & Storage' },
  { value: 'stdout', label: 'Stdout' , group: 'APIs & Triggers' },
  { value: 'sse', label: 'Server-Sent Events (SSE)' , group: 'APIs & Triggers' },
  { value: 'websocket', label: 'WebSocket' , group: 'Messaging & Streams' },
  { value: 'googlesheets', label: 'Google Sheets' , group: 'Files & Storage' },
  { value: 's3', label: 'AWS S3' , group: 'Files & Storage' },
  { value: 's3-parquet', label: 'AWS S3 Parquet' , group: 'Files & Storage' },
  { value: 'ftp', label: 'FTP / FTPS' , group: 'Files & Storage' },
  { value: 'discord', label: 'Discord' , group: 'Social Media' },
  { value: 'slack', label: 'Slack' , group: 'Social Media' },
  { value: 'twitter', label: 'Twitter (X)' , group: 'Social Media' },
  { value: 'facebook', label: 'Facebook' , group: 'Social Media' },
  { value: 'instagram', label: 'Instagram' , group: 'Social Media' },
  { value: 'linkedin', label: 'LinkedIn' , group: 'Social Media' },
  { value: 'tiktok', label: 'TikTok' , group: 'Social Media' },
  { value: 'failover', label: 'Failover Group' , group: 'APIs & Triggers' },
  { value: 'txgroup', label: 'Transactional Group (2PC)' , group: 'APIs & Triggers' },
  { value: 'txsql', label: 'Transactional SQL' , group: 'Databases' },
];

export const configComponents: Record<string, any> = {
  postgres: PostgresSinkConfig,
  mysql: DatabaseSinkConfig,
  mariadb: DatabaseSinkConfig,
  mssql: DatabaseSinkConfig,
  oracle: DatabaseSinkConfig,
  yugabyte: DatabaseSinkConfig,
  sqlite: DatabaseSinkConfig,
  clickhouse: DatabaseSinkConfig,
  snowflake: SnowflakeSinkConfig,
  elasticsearch: ElasticsearchSinkConfig,
  kafka: QueueSinkConfig,
  nats: QueueSinkConfig,
  redis: QueueSinkConfig,
  redis_set: RedisSetSinkConfig,
  rabbitmq: QueueSinkConfig,
  rabbitmq_queue: QueueSinkConfig,
  pubsub: QueueSinkConfig,
  kinesis: QueueSinkConfig,
  pulsar: QueueSinkConfig,
  ftp: FTPSinkConfig,
  googlesheets: GoogleSheetsSinkConfig,
  smtp: SMTPSinkConfig,
  sse: SSESinkConfig,
  salesforce: SalesforceSinkConfig,
  servicenow: ServiceNowSinkConfig,
  pinecone: PineconeSinkConfig,
  milvus: MilvusSinkConfig,
  pgvector: PgvectorSinkConfig,
  ml_dataset: MLDatasetSinkConfig,
  failover: FailoverSinkConfig,
  txgroup: TxGroupSinkConfig,
  txsql: TxSqlSinkConfig,
  sap: SapSinkConfig,
  dynamics365: Dynamics365SinkConfig,
  s3: S3SinkConfig,
  's3-parquet': S3ParquetSinkConfig,
  telegram: NotificationSinkConfig,
  fcm: FcmSinkConfig,
  discord: NotificationSinkConfig,
  slack: NotificationSinkConfig,
  http: HttpSinkConfig,
  panmail: PanmailSinkConfig,
  metis: MetisSinkConfig,
  agent: AgentSinkConfig,
  websocket: WebSocketSinkConfig,
  mqtt: MqttSinkConfig,
  file: FileSinkConfig,
  stdout: StdoutSinkConfig,
  eventstore: EventStoreSinkConfig,
  // DatabaseSinkConfig writes uri/database/table and the column mappings,
  // which is exactly what the factory reads for MongoDB. Listed explicitly so
  // it is a decision rather than the fall-through it used to be.
  mongodb: DatabaseSinkConfig,
  // Not offered in SINK_TYPES, but createSinkBase builds it and a sink of this
  // type can exist from the REST API. DatabaseSinkConfig writes hosts/keyspace/
  // table, which is what the factory reads for it.
  cassandra: DatabaseSinkConfig,
  twitter: SocialSinkConfig,
  facebook: SocialSinkConfig,
  instagram: SocialSinkConfig,
  linkedin: SocialSinkConfig,
  tiktok: SocialSinkConfig,
  database: DatabaseSinkConfig,
};

interface SinkFormProps {
  initialData?: Sink;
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
  availableFields?: any[];
  incomingPayload?: any;
  sinks?: Sink[];
  upstreamSource?: any;
  onRefreshFields?: () => void;
  isRefreshing?: boolean;
  /** In the workflow editor: the node's own step, what happens after the write. */
  afterWrite?: ReactNode;
}

export function SinkForm({
    initialData,
    isEditing = false,
    embedded = false,
    onSave,
    onCancel,
    vhost,
    workerID,
    availableFields,
    incomingPayload,
    upstreamSource,
    onRefreshFields,
    isRefreshing,
    afterWrite
}: SinkFormProps) {
  const navigate = useNavigate();
  const role = getSessionRole();
  const { availableVHosts } = useVHost();
  
  const {
    sink,
    testResult,
    setTestResult,
    testMutation,
    submitMutation,
    updateConfig,
    handleSinkChange,
    hasActiveReferencingWorkflow,
    referencingWorkflows,
    tables,
    loadingTables,
    tablesError,
    discoverTables,
    discoveredDatabases,
    isFetchingDBs,
    fetchDatabases
  } = useSinkForm({
    initialData,
    isEditing,
    embedded,
    onSave: (data) => {
        if (!embedded) navigate({ to: '/sinks' });
        if (onSave) onSave(data);
    },
    vhost,
    workerID
  });
  // The vhost whose secrets this sink's settings can reference.
  const secretNames = useVHostSecretNames(sink.vhost || vhost);

  const availableVHostsList = connectionVHostChoices(role, (availableVHosts || []) as any[], (availableVHosts || []) as string[]);

  // The same ['workers'] key SourceForm uses, so the two forms share one cache
  // entry and one request.
  //
  // This used to be a bare useEffect that dynamically imported the api module
  // and called setState on the result: no cache, no dedupe, no abort, and a
  // fresh request on every mount — including a setState after unmount if the
  // form closed while the request was in flight. A failing request also went
  // nowhere, leaving an empty picker with no explanation.
  const { data: workersResponse } = useQuery({
    queryKey: ['workers'],
    queryFn: async () => {
      const res = await apiFetch('/api/workers');
      // The worker picker is optional; an unavailable list must not fail the
      // whole form, so this degrades to empty rather than throwing.
      if (!res.ok) return { data: [], total: 0 };
      return res.json();
    },
    staleTime: 60_000,
  });
  const workers = workersResponse?.data ?? [];

  // Fetched here, not in the leaf: SinkWizard renders under a bare
  // MantineProvider in tests, and a useQuery inside SinkBasics would make every
  // one of them need a QueryClient. Same ['workspaces'] key as everywhere else,
  // so this shares one cache entry with the rest of the app.
  const { data: workspacesResponse } = useQuery({
    queryKey: ['workspaces'],
    queryFn: async () => {
      const res = await apiFetch('/api/workspaces');
      // Optional field: an unavailable list must not fail the whole form.
      if (!res.ok) return [];
      return res.json();
    },
    staleTime: 60_000,
  });
  const workspaces = Array.isArray(workspacesResponse) ? workspacesResponse : [];

  return (
    <Stack gap="md">
      {hasActiveReferencingWorkflow && (
        <Alert 
          icon={<IconAlertCircle size="1.2rem" />} 
          title="Sink in Use" 
          color="orange" 
          variant="light"
        >
          <Stack gap="xs">
            <Text size="sm" fw={500}>
              This sink is currently used by {referencingWorkflows.filter(w => w.active).length} active workflow(s).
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
        <SinkWizard 
          sink={sink}
          isEditing={isEditing}
          embedded={embedded}
          availableVHostsList={availableVHostsList}
          workers={workers}
          workspaces={workspaces}
          sinkTypes={SINK_TYPES}
          testMutation={testMutation}
          submitMutation={submitMutation}
          testResult={testResult}
          setTestResult={setTestResult}
          updateConfig={updateConfig}
          handleSinkChange={handleSinkChange}
          onCancel={() => {
            if (onCancel) { onCancel(); return; }
            // Never fall back to onSave(null): the save path treats its argument
            // as a real config and corrupts (or crashes on) the node.
            if (!embedded) navigate({ to: '/sinks' });
          }}
          configComponents={configComponents}
          availableFields={availableFields}
          incomingPayload={incomingPayload}
          upstreamSource={upstreamSource}
          onRefreshFields={onRefreshFields}
          isRefreshing={isRefreshing}
          afterWrite={afterWrite}
          discovery={{ tables, loadingTables, tablesError, discoverTables, discoveredDatabases, isFetchingDBs, fetchDatabases }}
        />
      </SecretNamesContext.Provider>
    </Stack>
  );
}
