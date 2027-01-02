import { Stack, Title, Text, List, Code, Select, Group } from '@mantine/core';
import { TextInput } from '@/components/shared/ReferenceInputs';
import { IconInfoCircle } from '@tabler/icons-react';
import { GrpcCallGuide } from './GrpcCallGuide';
interface SourceSetupInstructionsProps {
  sourceType: string;
  useCDCChecked: boolean;
  config: Record<string, any>;
  updateConfig: (key: string, value: any) => void;
}

const pollingNames: Record<string, string> = {
  mariadb: 'MariaDB', yugabyte: 'YugabyteDB', cassandra: 'Cassandra', scylladb: 'ScyllaDB', clickhouse: 'ClickHouse',
};

/** The notes of a source that polls: it needs nothing set up on the server. */
function PollingSetup({ name }: { name: string }) {
  return (
    <Stack gap="xs">
      <Title order={5}>{name} Setup</Title>
      <Text size="sm">Hermod reads each table for rows whose ID is above the last one seen. It reads no change log, so nothing has to be switched on in the database.</Text>
      <List size="sm" withPadding>
        <List.Item>Set the Incremental ID Field to a unique column that only grows, such as the primary key</List.Item>
        <List.Item>Grant <Code>SELECT</Code> on each table to the user</List.Item>
      </List>
    </Stack>
  );
}

export function SourceSetupInstructions({ sourceType, useCDCChecked, config, updateConfig }: SourceSetupInstructionsProps) {
  if (!useCDCChecked && !['http', 'sap', 'dynamics365', 'mainframe', 'kafka', 'nats', 'redis', 'rabbitmq', 'rabbitmq_queue', 'csv', 'eventstore', 'discord', 'slack', 'twitter', 'facebook', 'instagram', 'linkedin', 'tiktok', 'grpc'].includes(sourceType)) {
     return (
      <Group gap="xs" c="dimmed">
        <IconInfoCircle size="1.2rem" />
        <Text size="sm">Select a source type or enable CDC to see setup instructions.</Text>
      </Group>
    );
  }

  switch (sourceType) {
    case 'grpc':
      return <GrpcCallGuide path={config.path} hasApiKey={Boolean(config.api_key)} waits={config.response_mode === 'sync'} />;
    case 'mariadb':
    case 'yugabyte':
    case 'cassandra':
    case 'scylladb':
    case 'clickhouse':
      return <PollingSetup name={pollingNames[sourceType]} />;
    case 'postgres':
      return (
        <Stack gap="xs">
          <Title order={5}>PostgreSQL Setup</Title>
          <Text size="sm">To enable CDC, you need to:</Text>
          <List size="sm" withPadding>
            <List.Item>Set <Code>wal_level = logical</Code> in <Code>postgresql.conf</Code></List.Item>
            <List.Item>Restart the database</List.Item>
            <List.Item>Ensure the user has <Code>REPLICATION</Code> attributes or is a superuser</List.Item>
            <List.Item>Hermod will automatically create the publication and replication slot if they don't exist</List.Item>
          </List>
        </Stack>
      );
    case 'mysql':
      return (
        <Stack gap="xs">
          <Title order={5}>MySQL Setup</Title>
          <Text size="sm">To enable CDC, you need to:</Text>
          <List size="sm" withPadding>
            <List.Item>Enable binary logging: <Code>log-bin=mysql-bin</Code></List.Item>
            <List.Item>Set <Code>binlog_format=ROW</Code></List.Item>
            <List.Item>Set <Code>binlog_row_image=FULL</Code></List.Item>
            <List.Item>Grant <Code>REPLICATION SLAVE</Code>, <Code>REPLICATION CLIENT</Code>, and <Code>SELECT</Code> permissions to the user</List.Item>
          </List>
        </Stack>
      );
    case 'mongodb':
      return (
        <Stack gap="xs">
          <Title order={5}>MongoDB Setup</Title>
          <Text size="sm">Hermod uses Change Streams which require a Replica Set or Sharded Cluster.</Text>
          <List size="sm" withPadding>
            <List.Item>Ensure your MongoDB instance is running as a Replica Set</List.Item>
            <List.Item>The user must have <Code>read</Code> permissions on the databases/collections</List.Item>
          </List>
        </Stack>
      );
    case 'mssql':
      return (
        <Stack gap="xs">
          <Title order={5}>SQL Server Setup</Title>
          <Text size="sm">Enable CDC on the database and tables. You can use the "Auto Enable CDC" option or run these manually:</Text>
          <Code block>
            {`EXEC sys.sp_cdc_enable_db;
GO
EXEC sys.sp_cdc_enable_table
  @source_schema = N'dbo',
  @source_name   = N'MyTable',
  @role_name     = NULL;
GO`}
          </Code>
          <Text size="sm" c="dimmed">Note: SQL Server Agent must be running for CDC to work.</Text>
        </Stack>
      );
    case 'oracle':
      if (config.cdc_method !== 'logminer') {
        return (
          <Stack gap="xs">
            <Title order={5}>Oracle Setup</Title>
            <Text size="sm">Incremental polling reads each table for rows whose ID is above the last one seen. It sees inserts only: choose LogMiner to capture updates and deletes.</Text>
            <List size="sm" withPadding>
              <List.Item>Set the Incremental ID Field to an increasing column, such as the primary key</List.Item>
              <List.Item>Grant <Code>SELECT</Code> on each table to the user</List.Item>
            </List>
          </Stack>
        );
      }
      return (
        <Stack gap="xs">
          <Title order={5}>Oracle LogMiner Setup</Title>
          <Text size="sm">Run these once as a DBA (the first two in CDB$ROOT on a multitenant database):</Text>
          <List size="sm" withPadding>
            <List.Item>Archive logging: <Code>ALTER DATABASE ARCHIVELOG;</Code> (with the database mounted)</List.Item>
            <List.Item>Minimal supplemental logging: <Code>ALTER DATABASE ADD SUPPLEMENTAL LOG DATA;</Code></List.Item>
            <List.Item>Full row images for each table: <Code>ALTER TABLE owner.table ADD SUPPLEMENTAL LOG DATA (ALL) COLUMNS;</Code></List.Item>
            <List.Item>Grant <Code>LOGMINING</Code>, <Code>EXECUTE ON DBMS_LOGMNR</Code>, <Code>SELECT ANY TRANSACTION</Code>, and <Code>SELECT</Code> on <Code>V_$DATABASE</Code>, <Code>V_$LOGMNR_CONTENTS</Code>, <Code>V_$LOG</Code>, <Code>V_$LOGFILE</Code> and <Code>V_$ARCHIVED_LOG</Code></List.Item>
            <List.Item>To be warned before the archive space runs out: <Code>SELECT</Code> on <Code>V_$RECOVERY_FILE_DEST</Code> and <Code>V_$ARCHIVE_DEST</Code></List.Item>
          </List>
          <Text size="sm" c="dimmed">Test Connection checks the supplemental logging and names the statement that fixes what is missing.</Text>
        </Stack>
      );
    case 'db2':
      return (
        <Stack gap="xs">
          <Title order={5}>IBM DB2 Setup</Title>
          <Text size="sm">This build of Hermod has no DB2 driver: IBM's driver needs CGO and IBM's native client library, which the release images do not include. A DB2 source cannot connect until a build adds them.</Text>
        </Stack>
      );
    case 'http':
      return (
        <Stack gap="xs">
          <Title order={5}>HTTP Polling Setup</Title>
          <Text size="sm">Poll data from REST or OData APIs at regular intervals.</Text>
          <TextInput
            label="API URL"
            placeholder="https://api.example.com/data"
            value={config.url || ''}
            onChange={(e) => updateConfig('url', e.target.value)}
            required
          />
          <Select
            label="Method"
            data={['GET', 'POST']}
            value={config.method || 'GET'}
            onChange={(val) => updateConfig('method', val || 'GET')}
          />
          <TextInput
            label="Polling Interval"
            placeholder="1m, 1h, 30s"
            value={config.poll_interval || '1m'}
            onChange={(e) => updateConfig('poll_interval', e.target.value)}
            description="How often to call the API"
          />
          <TextInput
            label="Headers (Comma separated)"
            placeholder="Authorization: Bearer ..., X-Custom: value"
            value={config.headers || ''}
            onChange={(e) => updateConfig('headers', e.target.value)}
          />
          <TextInput
            label="Data Path (GJSON)"
            placeholder="value (for OData) or result.items"
            value={config.data_path || ''}
            onChange={(e) => updateConfig('data_path', e.target.value)}
            description="Path to the array of records in the response"
          />
        </Stack>
      );

    case 'sap':
      return (
        <Stack gap="xs">
          <Title order={5}>SAP OData Setup</Title>
          <Text size="sm">Poll data from SAP via OData services.</Text>
          <List size="sm" withPadding>
            <List.Item>Ensure the OData service is activated in <Code>/IWFND/MAINT_SERVICE</Code>.</List.Item>
            <List.Item>The user needs authorizations to call the OData service and read the data.</List.Item>
            <List.Item>For delta polling, use the <Code>$filter</Code> parameter with a timestamp field.</List.Item>
          </List>
        </Stack>
      );
    case 'dynamics365':
      return (
        <Stack gap="xs">
          <Title order={5}>Dynamics 365 / Dataverse Setup</Title>
          <Text size="sm">Use OAuth 2.0 client-credentials to access the Dataverse Web API.</Text>
          <List size="sm" withPadding>
            <List.Item>Register an app in Microsoft Entra ID and grant Dataverse API permissions.</List.Item>
            <List.Item>Set Resource to your environment URL, e.g., <Code>https://org.crm.dynamics.com</Code>.</List.Item>
            <List.Item>Use an entity set name like <Code>accounts</Code> or <Code>contacts</Code>.</List.Item>
            <List.Item>For incremental reads, set <Code>ID Field</Code> to a sortable column like <Code>modifiedon</Code> and optionally a <Code>$filter</Code>.</List.Item>
          </List>
        </Stack>
      );
    case 'mainframe':
      return (
        <Stack gap="xs">
          <Title order={5}>Mainframe Integration</Title>
          <Text size="sm">Connect to Mainframe systems (Z/OS) via DB2 or VSAM wrappers.</Text>
          <List size="sm" withPadding>
            <List.Item>For DB2, ensure the IBM DB2 driver is accessible.</List.Item>
            <List.Item>For VSAM, a REST/OData wrapper is recommended for modern connectivity.</List.Item>
            <List.Item>Specify the schema and table for DB2 sources.</List.Item>
          </List>
        </Stack>
      );
    case 'sqlite':
      return (
        <Stack gap="xs">
          <Title order={5}>SQLite Setup</Title>
          <Text size="sm">Provide the path to the SQLite database file.</Text>
          <List size="sm" withPadding>
            <List.Item>Hermod reads directly from the file</List.Item>
            <List.Item>Ensure the worker process has read permissions on the file and its directory</List.Item>
          </List>
        </Stack>
      );
    case 'kafka':
      return (
        <Stack gap="xs">
          <Title order={5}>Kafka Source</Title>
          <Text size="sm">Consumes messages from a Kafka topic.</Text>
          <List size="sm" withPadding>
            <List.Item>Provide the list of brokers and the topic name</List.Item>
            <List.Item>Group ID is used for offset management</List.Item>
            <List.Item>Supports SASL/Plain authentication</List.Item>
          </List>
        </Stack>
      );
    case 'nats':
      return (
        <Stack gap="xs">
          <Title order={5}>NATS Source</Title>
          <Text size="sm">Subscribes to a NATS subject.</Text>
          <List size="sm" withPadding>
            <List.Item>Specify the NATS server URL and Subject</List.Item>
            <List.Item>Optional Queue Group for load balancing across workers</List.Item>
          </List>
        </Stack>
      );
    case 'redis':
      return (
        <Stack gap="xs">
          <Title order={5}>Redis Source</Title>
          <Text size="sm">Reads from a Redis Stream.</Text>
          <List size="sm" withPadding>
            <List.Item>Provide the stream name and consumer group</List.Item>
            <List.Item>Hermod will manage offsets within the group</List.Item>
          </List>
        </Stack>
      );
    case 'rabbitmq':
      return (
        <Stack gap="xs">
          <Title order={5}>RabbitMQ Stream Source</Title>
          <Text size="sm">Reads from a RabbitMQ Stream.</Text>
          <List size="sm" withPadding>
            <List.Item>Requires RabbitMQ 3.9+ with the stream plugin enabled</List.Item>
            <List.Item>URL format: <Code>rabbitmq-stream://guest:guest@localhost:5552</Code></List.Item>
          </List>
        </Stack>
      );
    case 'rabbitmq_queue':
      return (
        <Stack gap="xs">
          <Title order={5}>RabbitMQ Queue Source</Title>
          <Text size="sm">Consumes from a standard RabbitMQ queue (AMQP).</Text>
          <List size="sm" withPadding>
            <List.Item>URL format: <Code>amqp://guest:guest@localhost:5672</Code></List.Item>
            <List.Item>Hermod will consume messages from the specified queue</List.Item>
          </List>
        </Stack>
      );
    case 'csv':
      return (
        <Stack gap="xs">
          <Title order={5}>CSV Source</Title>
          <Text size="sm">Reads data from a CSV file (Local, HTTP, or S3).</Text>
          <List size="sm" withPadding>
            <List.Item><b>Local:</b> Specify path or upload a file.</List.Item>
            <List.Item><b>HTTP:</b> Provide a URL to a CSV file. Optional custom headers for auth.</List.Item>
            <List.Item><b>S3:</b> Connect to AWS S3 or compatible storage (MinIO, etc).</List.Item>
            <List.Item>If "Has Header" is enabled, first row will be used as field names.</List.Item>
          </List>
        </Stack>
      );
    case 'eventstore':
      return (
        <Stack gap="xs">
          <Title order={5}>Event Store Source</Title>
          <Text size="sm">Replays events from the Hermod Event Store.</Text>
          <List size="sm" withPadding>
            <List.Item>Used for rebuilding projections (CQRS)</List.Item>
            <List.Item>Select the database driver and connection details</List.Item>
            <List.Item>Specify <Code>From Offset</Code> to start replaying from a specific point</List.Item>
          </List>
        </Stack>
      );
    case 'discord':
    case 'slack':
    case 'twitter':
    case 'facebook':
    case 'instagram':
    case 'linkedin':
    case 'tiktok':
      return (
        <Stack gap="xs">
          <Title order={5}>{sourceType.charAt(0).toUpperCase() + sourceType.slice(1)} Source</Title>
          <Text size="sm">Polls data from {sourceType}.</Text>
          <List size="sm" withPadding>
            <List.Item>Provide the required API credentials (tokens/IDs)</List.Item>
            <List.Item>Select the <Code>Mode</Code> to fetch posts, comments or statistics</List.Item>
            <List.Item>Adjust the <Code>Poll Interval</Code> to avoid rate limiting</List.Item>
            <List.Item>The engine will track the last processed message to avoid duplicates</List.Item>
          </List>
        </Stack>
      );
    default:
      return (
        <Group gap="xs" c="dimmed">
          <IconInfoCircle size="1.2rem" />
          <Text size="sm">Select a source type to see setup instructions.</Text>
        </Group>
      );
  }
}


