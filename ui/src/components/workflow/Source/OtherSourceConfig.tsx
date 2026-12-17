import { FormRow } from '@/components/common/FormRow';
import { Stack, Group, Select, MultiSelect, JsonInput, Text, Divider, Button, Badge, List, Paper, Box, Fieldset, Code } from '@mantine/core';
import { PasswordInput, TextInput } from '@/components/shared/ReferenceInputs';
import { CronInput } from '../../shared/CronInput';
import { GenerateToken } from '../../shared/GenerateToken';
import { GrpcCallGuide } from './GrpcCallGuide';
import { ResponseModeFields, RESPONSE_MODE_SYNC } from './ResponseModeFields';
import { GRPC_EXAMPLE_PATH } from './grpcContract';
import { FormLayoutBuilder } from '../../forms/FormLayoutBuilder';
import type { OptionConnection } from '../../forms/OptionsSourceEditor';
import { formFieldsFromConfig } from '../../forms/formFields';
import { formStyleFromConfig } from '../../forms/formStyle';
import { FormSourceSettings } from './FormSourceSettings';
import { useState } from 'react';
import { IconLayout } from '@tabler/icons-react';
interface OtherSourceConfigProps {
  config: Record<string, any>;
  updateConfig: (key: string, value: any) => void;
  sourceType: string;
  /** The source's vhost and the saved connections, for a form's loaded options. */
  vhost?: string;
  allSources?: OptionConnection[];
}

/** Who sends to a webhook source: anyone, or a mimir-server's webhook (internal/webhooks/transport/http/mimir.go). */
const WEBHOOK_SENDERS = [
  { value: '', label: 'Any sender' },
  { value: 'mimir', label: 'mimir-server events' },
];

/** The events a mimir-server webhook sends (mimir-server-sdk/webhook). */
export const MIMIR_EVENTS = [
  { value: 'training.finished', label: 'Training finished' },
  { value: 'training.failed', label: 'Training failed' },
  { value: 'training.queued', label: 'Training queued' },
  { value: 'model.accuracy_dropped', label: 'Model accuracy dropped' },
  { value: 'model.created', label: 'Model created' },
  { value: 'model.updated', label: 'Model updated' },
  { value: 'model.deleted', label: 'Model deleted' },
  { value: 'user.created', label: 'User created' },
  { value: 'user.deleted', label: 'User deleted' },
  { value: 'test', label: 'Test delivery' },
];

/** The saved events list is comma-separated text, as the endpoint reads it. */
const eventsOf = (text: unknown): string[] =>
  typeof text === 'string' && text.trim() ? text.split(',').map((e) => e.trim()).filter(Boolean) : [];

export function OtherSourceConfig({ config, updateConfig, sourceType, vhost, allSources }: OtherSourceConfigProps) {
  const [builderOpened, setBuilderOpened] = useState(false);
  const mimir = sourceType === 'webhook' && config.preset === 'mimir';

  const formFields = formFieldsFromConfig(config.fields);

  if (sourceType === 'cron') {
    return (
      <Stack gap="md">
        <CronInput 
          label="Cron Schedule" 
          placeholder="*/5 * * * *" 
          value={config.schedule ?? ''} 
          onChange={(val) => updateConfig('schedule', val)} 
          description="Standard cron expression or '@every 5m'. Example: '0 * * * *' (every hour)."
          required 
        />
        <JsonInput
          label="Static Payload"
          placeholder='{ "action": "trigger", "data": "hello" }'
          value={config.payload ?? ''}
          onChange={(val) => updateConfig('payload', val)}
          description="The message payload that will be emitted when the cron triggers."
          minRows={10}
          formatOnBlur
        />
        <Text size="sm" c="dimmed">
          The schedule starts one run at a time: a tick that comes while the last run is still going is skipped.
          Each run knows when the last successful run was due, as <Code>{'{{meta.last_success_at}}'}</Code> (empty
          before the first). Read what changed since then instead of a fixed window, so a failed run loses nothing,
          for example <Code>{'"LastUpdated" >= COALESCE(NULLIF({{meta.last_success_at}}, \'\')::timestamptz, now() - interval \'1 day\')'}</Code>.
        </Text>
        <TextInput
          label="Longest a run may take"
          placeholder="1h"
          value={config.max_run_duration ?? ''}
          onChange={(e) => updateConfig('max_run_duration', e.target.value)}
          description="After this the schedule stops waiting for a run it never heard back about and starts the next one. Steps keep their own time limits. Default 1h."
        />
      </Stack>
    );
  }

  if (sourceType === 'webhook' || sourceType === 'form' || sourceType === 'grpc') {
    return (
      <Stack gap="md">
        <TextInput 
          label={`${sourceType === 'webhook' ? 'Webhook' : sourceType === 'form' ? 'Form' : 'gRPC'} Path`}
          placeholder={sourceType === 'grpc' ? GRPC_EXAMPLE_PATH : `/api/${sourceType === 'webhook' ? 'webhooks' : 'forms'}/my-source`}
          value={config.path ?? ''}
          onChange={(e) => updateConfig('path', e.target.value)}
          description={sourceType === 'grpc' ? 'A name for this source, not a URL. Clients send it in PublishRequest.path, exactly as written here.' : `Relative path for the ${sourceType}. Full URL will be: http://hermod-host:8080/api/${sourceType === 'webhook' ? 'webhooks' : 'forms'}/YOUR_PATH.`}
          required 
        />
        {sourceType === 'webhook' && (
          <Select
            label="Sender"
            description="mimir-server signs each event with the webhook's secret and retries it for a day; choosing it checks the Mimir-Signature header and drops repeated deliveries."
            data={WEBHOOK_SENDERS}
            value={config.preset || ''}
            allowDeselect={false}
            onChange={(val) => updateConfig('preset', val || '')}
          />
        )}
        {sourceType === 'webhook' && !mimir && (
          <Select 
            label="HTTP Method" 
            data={['POST', 'PUT', 'GET']} 
            value={config.method || 'POST'} 
            onChange={(val) => updateConfig('method', val || 'POST')} 
          />
        )}
        {mimir && (
          <MultiSelect
            label="Events"
            description="Which events reach the workflow; the others are acknowledged and dropped. Empty takes every event."
            placeholder={eventsOf(config.events).length ? undefined : 'All events'}
            data={MIMIR_EVENTS}
            value={eventsOf(config.events)}
            onChange={(vals) => updateConfig('events', vals.join(','))}
            searchable
            clearable
          />
        )}
        
        {sourceType === 'form' && (
          <Stack gap="xs">
            <Group justify="space-between">
              <Text size="sm" fw={500}>Form Layout</Text>
              <Badge variant="light">{formFields.length} fields</Badge>
            </Group>
            <Button 
              leftSection={<IconLayout size="1rem" />} 
              variant="light" 
              onClick={() => setBuilderOpened(true)}
            >
              Configure Form Fields
            </Button>
            {formFields.length > 0 && (
              <Paper withBorder p="xs" radius="sm" bg="var(--mantine-color-body)">
                <Text size="xs" fw={700} c="dimmed" mb={4}>FIELDS SUMMARY:</Text>
                <Box style={{ maxHeight: '100px', overflowY: 'auto' }}>
                  <List size="xs" spacing={2}>
                    {formFields.map((f, i) => (
                      <List.Item key={f.id || i}>
                        <Group gap={4}>
                          <Text span fw={500}>{f.label || f.name || f.type}</Text>
                          <Badge size="xs" variant="outline">{f.type}</Badge>
                        </Group>
                      </List.Item>
                    ))}
                  </List>
                </Box>
              </Paper>
            )}
            {/* Mounted only while open, so it starts from the config as saved now rather than as it was on first render. */}
            {builderOpened && <FormLayoutBuilder 
              opened={builderOpened}
              onClose={() => setBuilderOpened(false)}
              initialFields={formFields}
              initialTitle={config.form_title}
              initialDescription={config.form_description}
              initialStyle={formStyleFromConfig(config.form_style)}
              submitLabel={config.submit_label}
              vhost={vhost}
              connections={allSources}
              onApply={(fields, title, description, style) => {
                updateConfig('fields', fields);
                if (title) updateConfig('form_title', title);
                if (description) updateConfig('form_description', description);
                if (style) updateConfig('form_style', style);
                setBuilderOpened(false);
              }}
            />}

            <Divider my="sm" label="Submission Parameters" labelPosition="left" />
            <Fieldset radius="md" legend="Parameters to include with submissions">
              <Stack gap="sm">
                <Text size="xs" c="dimmed">These parameters are merged into the submitted payload by the server and/or client embed.</Text>
                <TextInput 
                  label="Include Query Params (comma-separated keys)"
                  placeholder="utm_source, campaign, user_id"
                  value={config.form_param_keys || ''}
                  onChange={(e) => updateConfig('form_param_keys', e.target.value)}
                />
                <JsonInput 
                  label="Extra Params (JSON)"
                  placeholder='{ "app": "marketing-site", "channel": "lead" }'
                  value={config.form_extra_params || ''}
                  onChange={(val) => updateConfig('form_extra_params', val)}
                  minRows={6}
                  formatOnBlur
                />
              </Stack>
            </Fieldset>

            <Divider my="sm" label="Sending and security" labelPosition="left" />
            <FormSourceSettings config={config} updateConfig={updateConfig} />
          </Stack>
        )}

        {/* A form source answers browsers and checks no key, so it is not offered one; mimir-server sends none. */}
        {sourceType !== 'form' && !mimir && (
          <GenerateToken
            label="API Key (Optional)"
            value={config.api_key || ''}
            onChange={(val) => updateConfig('api_key', val)}
          />
        )}
        {sourceType === 'grpc' ? (
          <>
            <Text size="xs" c="dimmed">If provided, every call must carry this value as gRPC metadata <Code>x-api-key</Code>.</Text>
            <Divider my="xs" />
            <ResponseModeFields config={config} updateConfig={updateConfig} />
            <Divider my="xs" />
            <GrpcCallGuide
              path={config.path}
              hasApiKey={Boolean(config.api_key)}
              waits={config.response_mode === RESPONSE_MODE_SYNC}
            />
          </>
        ) : mimir ? (
          <>
            <PasswordInput
              label="Webhook secret"
              placeholder="whsec_…"
              value={config.secret || ''}
              onChange={(e) => updateConfig('secret', e.target.value)}
              description="Shown once when the webhook is made on the mimir console. Every delivery is checked against it; without it no delivery is taken."
              required
            />
            <Text size="xs" c="dimmed">
              The signature travels in <Code>Mimir-Signature</Code>. Each message carries the event as sent (<Code>id</Code>,{' '}
              <Code>type</Code>, <Code>time</Code>, <Code>data</Code>), with the type in the <Code>mimir_event</Code> metadata.
            </Text>
            <Divider my="xs" />
            <ResponseModeFields config={config} updateConfig={updateConfig} />
          </>
        ) : sourceType === 'webhook' ? (
          <>
            <Text size="xs" c="dimmed">If provided, every request must carry this value in the <Code>X-API-Key</Code> header.</Text>
            <PasswordInput
              label="Signing secret (Optional)"
              placeholder="Shared with the sender"
              value={config.secret || ''}
              onChange={(e) => updateConfig('secret', e.target.value)}
              description="If provided, every request must be signed with it: the HMAC-SHA256 of the request body, hex-encoded, sent as sha256=<hex>."
            />
            <Text size="xs" c="dimmed">
              The signature travels in <Code>X-Hub-Signature-256</Code>, or <Code>X-Webhook-Signature</Code>. A source with
              both a key and a signing secret asks for both.
            </Text>
            <Divider my="xs" />
            <ResponseModeFields config={config} updateConfig={updateConfig} />
          </>
        ) : null}
      </Stack>
    );
  }


  if (sourceType === 'googlesheets') {
    return (
      <Stack gap="md">
        <TextInput 
          label="Spreadsheet ID" 
          placeholder="1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms" 
          value={config.spreadsheet_id ?? ''} 
          onChange={(e) => updateConfig('spreadsheet_id', e.target.value)} 
          required 
        />
        <TextInput 
          label="Range" 
          placeholder="Sheet1!A1:Z" 
          value={config.range ?? ''} 
          onChange={(e) => updateConfig('range', e.target.value)} 
          required 
        />
        <JsonInput
          label="Credentials (JSON)"
          placeholder='{ "type": "service_account", ... }'
          value={config.credentials ?? ''}
          onChange={(val) => updateConfig('credentials', val)}
          minRows={10}
          formatOnBlur
          required
        />
      </Stack>
    );
  }

  if (sourceType === 'googleanalytics') {
    return (
      <Stack gap="md">
        <TextInput 
          label="Property ID" 
          placeholder="123456789" 
          value={config.property_id ?? ''} 
          onChange={(e) => updateConfig('property_id', e.target.value)} 
          required 
          description="Google Analytics 4 Property ID"
        />
        <JsonInput
          label="Credentials JSON"
          placeholder='{ "type": "service_account", ... }'
          value={config.credentials_json ?? ''}
          onChange={(val) => updateConfig('credentials_json', val)}
          required
          minRows={5}
          formatOnBlur
        />
        <TextInput 
          label="Metrics" 
          placeholder="activeUsers,sessions" 
          value={config.metrics ?? ''} 
          onChange={(e) => updateConfig('metrics', e.target.value)} 
          required 
          description="Comma-separated list of metrics"
        />
        <TextInput 
          label="Dimensions" 
          placeholder="city,pagePath" 
          value={config.dimensions ?? ''} 
          onChange={(e) => updateConfig('dimensions', e.target.value)} 
          required 
          description="Comma-separated list of dimensions"
        />
        <TextInput 
          label="Poll Interval" 
          placeholder="1h" 
          value={config.poll_interval ?? ''} 
          onChange={(e) => updateConfig('poll_interval', e.target.value)} 
        />
      </Stack>
    );
  }

  if (sourceType === 'firebase') {
    return (
      <Stack gap="md">
        <TextInput 
          label="Project ID" 
          placeholder="my-project-id" 
          value={config.project_id ?? ''} 
          onChange={(e) => updateConfig('project_id', e.target.value)} 
          required 
        />
        <TextInput 
          label="Collection" 
          placeholder="users" 
          value={config.collection ?? ''} 
          onChange={(e) => updateConfig('collection', e.target.value)} 
          required 
        />
        <JsonInput
          label="Credentials JSON"
          placeholder='{ "type": "service_account", ... }'
          value={config.credentials_json ?? ''}
          onChange={(val) => updateConfig('credentials_json', val)}
          required
          minRows={5}
          formatOnBlur
        />
        <TextInput 
          label="Timestamp Field" 
          placeholder="updated_at" 
          value={config.timestamp_field ?? ''} 
          onChange={(e) => updateConfig('timestamp_field', e.target.value)} 
          description="Field used to track last processed document"
        />
        <TextInput 
          label="Poll Interval" 
          placeholder="1m" 
          value={config.poll_interval ?? ''} 
          onChange={(e) => updateConfig('poll_interval', e.target.value)} 
        />
      </Stack>
    );
  }

  if (sourceType === 'http') {
    return (
      <Stack gap="md">
        <TextInput label="URL" placeholder="https://api.example.com/data" value={config.url ?? ''} onChange={(e) => updateConfig('url', e.target.value)} required />
        <Select 
          label="Method" 
          data={['GET', 'POST']} 
          value={config.method || 'GET'} 
          onChange={(val) => updateConfig('method', val || 'GET')} 
        />
        <TextInput 
          label="Poll Interval" 
          placeholder="1m" 
          value={config.poll_interval ?? ''} 
          onChange={(e) => updateConfig('poll_interval', e.target.value)} 
          description="How often to poll the endpoint (e.g. 1m, 1h, 30s)"
        />
        <TextInput 
          label="Headers (Comma separated)" 
          placeholder="Authorization: Bearer token, Content-Type: application/json" 
          value={config.headers ?? ''} 
          onChange={(e) => updateConfig('headers', e.target.value)} 
        />
        <TextInput 
          label="Data Path (GJSON)" 
          placeholder="data.items" 
          value={config.data_path ?? ''} 
          onChange={(e) => updateConfig('data_path', e.target.value)} 
          description="Path to the data in the JSON response using GJSON syntax."
        />
      </Stack>
    );
  }

  if (sourceType === 'graphql') {
    return (
      <Stack gap="md">
        <TextInput label="Endpoint URL" placeholder="https://api.example.com/graphql" value={config.url ?? ''} onChange={(e) => updateConfig('url', e.target.value)} required />
        <JsonInput
          label="Query"
          placeholder="query { ... }"
          value={config.query ?? ''}
          onChange={(val) => updateConfig('query', val)}
          minRows={8}
          required
        />
        <TextInput label="Poll Interval" placeholder="1m" value={config.poll_interval ?? ''} onChange={(e) => updateConfig('poll_interval', e.target.value)} />
      </Stack>
    );
  }

  if (sourceType === 'websocket') {
    return (
      <Stack gap="md">
        <TextInput 
          label="WebSocket URL" 
          placeholder="wss://example.com/stream" 
          value={config.url ?? ''} 
          onChange={(e) => updateConfig('url', e.target.value)} 
          required 
        />
        <TextInput 
          label="Headers (Comma separated)" 
          placeholder="Authorization: Bearer token, X-Custom: value" 
          value={config.headers ?? ''} 
          onChange={(e) => updateConfig('headers', e.target.value)} 
        />
        <TextInput 
          label="Subprotocols" 
          placeholder="proto1, proto2" 
          value={config.subprotocols ?? ''} 
          onChange={(e) => updateConfig('subprotocols', e.target.value)} 
        />
        <FormRow>
          <TextInput 
            label="Connect Timeout" 
            placeholder="10s" 
            value={config.connect_timeout ?? ''} 
            onChange={(e) => updateConfig('connect_timeout', e.target.value)} 
            description="Initial connection timeout"
            mih={80}
          />
          <TextInput 
            label="Read Timeout" 
            placeholder="10s" 
            value={config.read_timeout ?? ''} 
            onChange={(e) => updateConfig('read_timeout', e.target.value)} 
            description="Message read timeout"
            mih={80}
          />
        </FormRow>
        <FormRow>
          <TextInput 
            label="Heartbeat Interval" 
            placeholder="30s" 
            value={config.heartbeat_interval ?? ''} 
            onChange={(e) => updateConfig('heartbeat_interval', e.target.value)} 
            description="Keep-alive ping frequency"
            mih={80}
          />
          <TextInput 
            label="Reconnect Base" 
            placeholder="1s" 
            value={config.reconnect_base ?? ''} 
            onChange={(e) => updateConfig('reconnect_base', e.target.value)} 
            description="Initial backoff delay"
            mih={80}
          />
        </FormRow>
        <FormRow>
          <TextInput 
            label="Reconnect Max" 
            placeholder="30s" 
            value={config.reconnect_max ?? ''} 
            onChange={(e) => updateConfig('reconnect_max', e.target.value)} 
            description="Maximum backoff delay"
            mih={80}
          />
          <TextInput 
            label="Max Message Bytes" 
            placeholder="1048576" 
            value={config.max_message_bytes ?? ''} 
            onChange={(e) => updateConfig('max_message_bytes', e.target.value)} 
            description="Maximum message size"
            mih={80}
          />
        </FormRow>
        <Divider my="xs" />
        <ResponseModeFields
          config={config}
          updateConfig={updateConfig}
          description="Asynchronous only reads. Synchronous writes a result frame back on the same connection for each frame read, once the workflow has finished with it; the frame's id is echoed."
        />
      </Stack>
    );
  }

  return null;
}


