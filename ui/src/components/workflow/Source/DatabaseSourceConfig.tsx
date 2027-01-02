import { FormRow } from '@/components/common/FormRow';
import { Stack, Group, Divider, Checkbox, NumberInput, Fieldset, Switch, Text, Radio, Select } from '@mantine/core';
import { PasswordInput, TextInput } from '@/components/shared/ReferenceInputs';
import { PostgresReplicationConfig } from './PostgresReplicationConfig';
import { ConnectionUrlPaste } from '../../shared/ConnectionUrlPaste';
import { PollingLimits } from '@/components/connections/PollingLimits';
import { pollsForRows } from '@/lib/polling';
import { durationError } from '@/utils/duration';

/** What is wrong with an optional duration; blank keeps the default. The pool reads no "d". */
const poolDurationError = (text?: string) => (text?.trim() ? durationError(text, false) : null);

interface DatabaseSourceConfigProps {
  type: string;
  config: Record<string, any>;
  updateConfig: (key: string, value: any) => void;
  tablesInput?: React.ReactNode;
  databaseInput?: React.ReactNode;
}

export function DatabaseSourceConfig({ type, config, updateConfig, tablesInput, databaseInput }: DatabaseSourceConfigProps) {
  const useCDCChecked = config.use_cdc !== 'false';
  // These have no change log reader: switched on they poll, by the ID field.
  const polls = pollsForRows({ type, config });
  
  const cdcSwitch = (
    <Group justify="space-between" mb="sm">
      <Stack gap={0}>
        <Text size="sm" fw={500}>Capture Data Changes (CDC)</Text>
        <Text size="xs" c="dimmed">{polls ? 'Checks the tables for new rows' : 'Enable real-time change tracking vs periodic polling'}</Text>
      </Stack>
      {/*
        The visible text sits in a sibling Stack for layout, so it is not the
        switch's accessible name — screen readers announced this control as an
        unlabelled toggle, and it could not be targeted by its label at all.
        aria-label restates the visible text so the two agree.
      */}
      <Switch
        checked={useCDCChecked}
        onChange={(e) => updateConfig('use_cdc', e.target.checked ? 'true' : 'false')}
        aria-label="Capture Data Changes (CDC)"
      />
    </Group>
  );

  const pollingOff = (
    <Text size="sm" c="dimmed">
      Switched off, Hermod reads nothing from these tables by itself. Lookups and scheduled queries can still use this connection.
    </Text>
  );

  const pollFields = (
    <FormRow>
      <TextInput 
        label="Incremental ID Field" 
        placeholder="id" 
        value={config.id_field || ''} 
        onChange={(e) => updateConfig('id_field', e.target.value)} 
        description={polls ? 'A unique column that only grows, such as the primary key' : 'Primary key or auto-inc field'}
        mih={80}
      />
      <TextInput 
        label="Poll Interval" 
        placeholder="5s" 
        value={config.poll_interval || '5s'} 
        onChange={(e) => updateConfig('poll_interval', e.target.value)} 
        description="Delay between polls"
        mih={80}
      />
    </FormRow>
  );

  if (type === 'sqlite') {
    return (
      <Stack gap="md">
        {cdcSwitch}
        <TextInput 
          label="Database File Path" 
          placeholder="hermod.db" 
          value={config.path || config.connection_string || ''} 
          onChange={(e) => updateConfig('path', e.target.value)} 
          required 
        />
        {tablesInput}
        {useCDCChecked ? <PollingLimits type={type} config={config} /> : pollingOff}
        <Divider label="Initial Snapshot" labelPosition="center" />
        <FormRow>
          <NumberInput 
            label="Batch Size" 
            value={parseInt(config.snapshot_batch_size) || 1000} 
            onChange={(val) => updateConfig('snapshot_batch_size', val.toString())} 
            description="Number of records per batch"
            mih={80}
          />
          <NumberInput 
            label="Parallelism" 
            value={parseInt(config.snapshot_parallelism) || 1} 
            onChange={(val) => updateConfig('snapshot_parallelism', val.toString())} 
            description="Number of parallel threads"
            mih={80}
          />
        </FormRow>
      </Stack>
    );
  }

  return (
    <Stack gap="md">
      {cdcSwitch}
      
      <Fieldset legend="Connection Details">
        <Stack gap="sm">
          {type !== 'cassandra' && type !== 'scylladb' && (
            <ConnectionUrlPaste
              updateConfig={updateConfig}
              applyKeys={
                type === 'mongodb'
                  ? ['host', 'port', 'user', 'password', 'database', 'uri']
                  : ['host', 'port', 'user', 'password', 'database', 'sslmode']
              }
            />
          )}
          <FormRow>
            {type === 'cassandra' || type === 'scylladb' ? (
              <TextInput 
                label="Hosts" 
                placeholder="localhost:9042, localhost:9043" 
                value={config.hosts || ''} 
                onChange={(e) => updateConfig('hosts', e.target.value)} 
                description="Comma-separated contact points"
                required 
                mih={80}
              />
            ) : (
              <>
                <TextInput 
                  label="Host" 
                  placeholder="localhost" 
                  value={config.host || ''} 
                  onChange={(e) => updateConfig('host', e.target.value)} 
                  required 
                  description="Database server host"
                  mih={80}
                />
                <TextInput 
                  label="Port" 
                  placeholder="5432" 
                  value={config.port || ''} 
                  onChange={(e) => updateConfig('port', e.target.value)} 
                  description="Database port number"
                  mih={80}
                />
              </>
            )}
          </FormRow>
          <FormRow>
            <TextInput 
              label="User" 
              placeholder="user" 
              value={config.user || ''} 
              onChange={(e) => updateConfig('user', e.target.value)} 
              description="Database username"
              mih={80}
            />
            <PasswordInput 
              label="Password" 
              placeholder="password" 
              value={config.password || ''} 
              onChange={(e) => updateConfig('password', e.target.value)} 
              description="Database password"
              mih={80}
            />
          </FormRow>
          {type === 'mongodb' ? (
            <FormRow>
              <TextInput 
                label="Database" 
                placeholder="my-db" 
                value={config.database || ''} 
                onChange={(e) => updateConfig('database', e.target.value)} 
                required 
                description="Target database name"
                mih={80}
              />
              <TextInput 
                label="Collection" 
                placeholder="my-collection" 
                value={config.collection || ''} 
                onChange={(e) => updateConfig('collection', e.target.value)} 
                required 
                description="Target collection name"
                mih={80}
              />
            </FormRow>
          ) : databaseInput}
          
          {type === 'mongodb' && (
             <TextInput 
              label="OR Connection URI (Overrides individual fields)" 
              placeholder="mongodb://..." 
              value={config.uri || ''}
              onChange={(e) => updateConfig('uri', e.target.value)}
            />
          )}
          
          {type === 'postgres' && (
            <FormRow>
              <TextInput
                label="SSL Mode"
                description="disable, require, verify-ca or verify-full"
                placeholder="disable"
                value={config.sslmode || 'disable'}
                onChange={(e) => updateConfig('sslmode', e.target.value)}
                mih={80}
              />
              {/* A Select rather than a checkbox, so the row's two fields have the
                  same anatomy (label, description, input) and the same height. */}
              {/* "Detect" saves no value: Hermod then asks the server which
                  port it listens on, and a proxy in between gives itself away.
                  Either explicit choice turns that detection off. */}
              <Select
                label="PgBouncer"
                description="Through PgBouncer, the simple protocol is used"
                data={[
                  { value: 'auto', label: 'Detect automatically' },
                  { value: 'false', label: 'Not used: direct connection' },
                  { value: 'true', label: 'Used, in transaction or statement mode' },
                ]}
                value={config.pgbouncer === 'true' || config.pgbouncer === 'false' ? config.pgbouncer : 'auto'}
                onChange={(v) => updateConfig('pgbouncer', v === 'true' || v === 'false' ? v : '')}
                allowDeselect={false}
                mih={80}
              />
            </FormRow>
          )}

          {type === 'postgres' && (
            <NumberInput
              label="Max connections"
              description="Shared by every workflow on this source, per Hermod worker. Blank keeps the default of 50."
              placeholder="50"
              min={1}
              allowDecimal={false}
              value={config.pool_max_conns ? Number(config.pool_max_conns) : ''}
              onChange={(v) => updateConfig('pool_max_conns', v === '' ? '' : String(v))}
            />
          )}

          {/* PgBouncer and firewalls drop idle connections, and a lookup sent on a
              dropped one is answered with "connection reset by peer". The lost
              connection diagnosis names the first field, so keep its label. */}
          {type === 'postgres' && (
            <FormRow>
              <TextInput
                label="Close idle connections after"
                description="Set it below the idle limit of PgBouncer or a firewall"
                placeholder="30s"
                value={config.pool_max_conn_idle_time || ''}
                onChange={(e) => updateConfig('pool_max_conn_idle_time', e.target.value.trim())}
                error={poolDurationError(config.pool_max_conn_idle_time)}
                mih={80}
              />
              <TextInput
                label="Replace connections after"
                description="Even ones in use, once their query is done"
                placeholder="30m"
                value={config.pool_max_conn_lifetime || ''}
                onChange={(e) => updateConfig('pool_max_conn_lifetime', e.target.value.trim())}
                error={poolDurationError(config.pool_max_conn_lifetime)}
                mih={80}
              />
            </FormRow>
          )}
        </Stack>
      </Fieldset>

      <Fieldset legend="Tracking & Performance">
        <Stack gap="sm">
          {tablesInput}
          
          {useCDCChecked ? (
            <>
              {type === 'postgres' && (
                <PostgresReplicationConfig type={type} config={config} updateConfig={updateConfig} />
              )}
              {type === 'oracle' && (
                <OracleCdcMethod config={config} updateConfig={updateConfig} />
              )}
              {polls && type !== 'oracle' && pollFields}
              <PollingLimits type={type} config={config} />
              {type === 'mssql' && (
                <Checkbox 
                  label="Auto Enable CDC" 
                  checked={config.auto_enable_cdc !== 'false'} 
                  onChange={(e) => updateConfig('auto_enable_cdc', e.target.checked ? 'true' : 'false')} 
                  description="Automatically enable CDC on database/tables if not set"
                />
              )}
            </>
          ) : polls || type === 'oracle' ? (
            pollingOff
          ) : pollFields}

          <Divider label="Initial Snapshot" labelPosition="center" />
          <FormRow>
            <NumberInput 
              label="Batch Size" 
              value={parseInt(config.snapshot_batch_size) || 1000} 
              onChange={(val) => updateConfig('snapshot_batch_size', val.toString())} 
              description="Records per batch"
              mih={80}
            />
            <NumberInput 
              label="Parallelism" 
              value={parseInt(config.snapshot_parallelism) || 1} 
              onChange={(val) => updateConfig('snapshot_parallelism', val.toString())} 
              description="Parallel fetch threads"
              mih={80}
            />
          </FormRow>
        </Stack>
      </Fieldset>
    </Stack>
  );
}

// Oracle CDC either polls for rows above the last id seen, which sees inserts
// only, or reads inserts, updates and deletes from the redo logs with LogMiner.
// The factory reads cdc_method; empty means incremental, as before.
function OracleCdcMethod({ config, updateConfig }: { config: Record<string, any>; updateConfig: (key: string, value: any) => void }) {
  const method = config.cdc_method === 'logminer' ? 'logminer' : 'incremental';
  return (
    <Stack gap="sm">
      <Radio.Group
        label="Change capture method"
        value={method}
        onChange={(v) => updateConfig('cdc_method', v)}
      >
        <Stack gap="xs" mt="xs">
          <Radio value="incremental" label="Incremental polling" description="Polls each table for rows above the last ID seen. Sees inserts only." />
          <Radio value="logminer" label="LogMiner" description="Reads inserts, updates and deletes from the redo logs. Needs archive logging and supplemental logging." />
        </Stack>
      </Radio.Group>
      {method === 'logminer' ? (
        <FormRow>
          <TextInput
            label="Pluggable database (PDB)"
            placeholder="ORCLPDB1"
            value={config.pdb_name || ''}
            onChange={(e) => updateConfig('pdb_name', e.target.value)}
            description="Only when connected to CDB$ROOT. Leave empty when connected to the PDB itself."
            mih={80}
          />
          <TextInput
            label="Poll Interval"
            placeholder="5s"
            value={config.poll_interval || '5s'}
            onChange={(e) => updateConfig('poll_interval', e.target.value)}
            description="Delay between reads of the redo logs when idle"
            mih={80}
          />
          <Checkbox
            label="Load existing rows first"
            description="Emit the tables' current rows as snapshots before the first change"
            checked={config.initial_load === 'true'}
            onChange={(e) => updateConfig('initial_load', e.target.checked ? 'true' : 'false')}
          />
        </FormRow>
      ) : (
        <FormRow>
          <TextInput
            label="Incremental ID Field"
            placeholder="ID"
            value={config.id_field || ''}
            onChange={(e) => updateConfig('id_field', e.target.value)}
            description="An increasing column such as the primary key"
            mih={80}
          />
          <TextInput
            label="Poll Interval"
            placeholder="5s"
            value={config.poll_interval || '5s'}
            onChange={(e) => updateConfig('poll_interval', e.target.value)}
            description="Delay between polls"
            mih={80}
          />
        </FormRow>
      )}
    </Stack>
  );
}
