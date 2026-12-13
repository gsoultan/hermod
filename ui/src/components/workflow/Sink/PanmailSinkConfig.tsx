import {
  Textarea,
  Stack,
  Divider,
  Switch,
  Alert,
  Code,
  Text,
  NumberInput,
  SegmentedControl,
  Center,
} from '@mantine/core';
import { useMediaQuery } from '@mantine/hooks';
import { PasswordInput, TextInput } from '@/components/shared/ReferenceInputs';
import { IconMail, IconAlertTriangle, IconBrandWhatsapp, IconDeviceMobileMessage } from '@tabler/icons-react';
import { panmailChannel } from '@/lib/connectorRequirements';
import { PanmailPushFields } from './PanmailPushFields';
import { PanmailWhatsAppFields } from './PanmailWhatsAppFields';
import { jsonShapeProblem } from './panmailJson';
import { FormRow } from '@/components/common/FormRow';
import { isRowTemplate } from '@/lib/vhostSecrets';

interface PanmailSinkConfigProps {
  config: any;
  updateConfig: (key: string, value: any) => void;
}

/**
 * The panmail sink sends each message through a panmail gateway's API as an
 * email, an FCM push notification or a WhatsApp template — the `channel` key.
 * Blank is email, so a sink saved before channels existed opens as it was.
 *
 * Keys match `createSinkBase` case "panmail", `panmailChannelConfig` and
 * `pkg/comm/sink/panmail`.
 */

const CHANNEL_COPY = {
  email: {
    scope: 'email:send',
    provider: 'From the Email Providers page. Required — the gateway will not guess, because the wrong guess sends from the wrong domain.',
  },
  push: {
    scope: 'push:send',
    provider: 'The FCM push provider, from the Push Providers page. It holds the Firebase credentials, so Hermod never does.',
  },
  whatsapp: {
    scope: 'whatsapp:send',
    provider: 'The WhatsApp number to send from, from the WhatsApp Numbers page. Its approved templates are the ones you can send.',
  },
} as const;

const channelLabel = (icon: React.ReactNode, text: string) => (
  <Center style={{ gap: 6 }}>
    {icon}
    <span>{text}</span>
  </Center>
);

export function PanmailSinkConfig({ config, updateConfig }: PanmailSinkConfigProps) {
  const idempotent = config.enable_idempotency === 'true';
  // Between them these two decide where a tenant-wide API key is sent. Template
  // either and a row is making that decision, which is what the allowlist bounds
  // — `panmail.New` refuses to start without one.
  // A secret is resolved once, when the sink connects, so it routes nothing.
  const routed = isRowTemplate(config.base_url) || isRowTemplate(config.api_key);
  const channel = panmailChannel(config);
  const copy = CHANNEL_COPY[channel];
  const metadataProblem = jsonShapeProblem(config.metadata_json, 'object');
  // Three labelled choices do not fit side by side on a phone.
  const narrow = useMediaQuery('(max-width: 36em)');

  return (
    <Stack gap="md">
      <Stack gap={4}>
        <Text size="sm" fw={500} id="panmail-channel-label">
          Send each message as
        </Text>
        <SegmentedControl
          aria-labelledby="panmail-channel-label"
          fullWidth
          orientation={narrow ? 'vertical' : 'horizontal'}
          value={channel}
          onChange={(v) => updateConfig('channel', v)}
          data={[
            { value: 'email', label: channelLabel(<IconMail size="1rem" />, 'Email') },
            { value: 'push', label: channelLabel(<IconDeviceMobileMessage size="1rem" />, 'Push (FCM)') },
            { value: 'whatsapp', label: channelLabel(<IconBrandWhatsapp size="1rem" />, 'WhatsApp') },
          ]}
        />
        <Text size="xs" c="dimmed">
          One gateway and key for all three. The gateway, provider, retries and duplicate suppression below are shared;
          the message fields follow the channel.
        </Text>
      </Stack>

      <FormRow cols={2}>
        <TextInput
          label="Gateway URL"
          placeholder="https://mail.example.com"
          value={config.base_url || ''}
          onChange={(e) => updateConfig('base_url', e.currentTarget.value)}
          description="The gateway's origin, not a path. Plaintext http is refused unless the host is loopback — the API key travels in a header. Templated, but see Allowed gateway hosts."
          leftSection={<IconMail size="1rem" />}
          required
        />
        <PasswordInput
          label="API key"
          placeholder="Paste the key"
          value={config.api_key || ''}
          onChange={(e) => updateConfig('api_key', e.currentTarget.value)}
          description={`Created under Settings → API Keys, with the ${copy.scope} scope. It carries the tenant. Templated, so one sink can send for many tenants.`}
          required
        />
      </FormRow>

      {routed && (
        <>
          <Alert icon={<IconAlertTriangle size="1rem" />} color="orange" variant="light">
            The gateway URL or API key is a template, so the row decides where a tenant-wide
            credential is sent. List the hosts that are legitimate — a message naming anything else
            is refused before the key leaves this process.
          </Alert>
          <FormRow cols={1}>
            <TextInput
              label="Allowed gateway hosts"
              placeholder="*.mail.example.com, mail.example.com"
              value={config.allowed_hosts || ''}
              onChange={(e) => updateConfig('allowed_hosts', e.currentTarget.value)}
              description="Comma-separated hostnames. A leading *. covers subdomains of a domain with at least two labels — *.com is refused, it bounds nothing."
              required
            />
          </FormRow>
        </>
      )}

      <FormRow cols={channel === 'email' ? 2 : 1}>
        <TextInput
          label="Provider ID"
          placeholder="0f8b…"
          value={config.provider_id || ''}
          onChange={(e) => updateConfig('provider_id', e.currentTarget.value)}
          description={`${copy.provider} Templated; a rendering that is empty is refused, not sent.`}
          required
        />
        {channel === 'email' && (
          <TextInput
            label="From"
            placeholder="noreply@example.com"
            value={config.from || ''}
            onChange={(e) => updateConfig('from', e.currentTarget.value)}
            description="Must be an address the provider is authorised to send as."
            required
          />
        )}
      </FormRow>

      <Text size="xs" c="dimmed">
        Every text field above and below is a Go template over the message:{' '}
        <Code>{'{{.id}}'}</Code>, <Code>{'{{.operation}}'}</Code>, <Code>{'{{.table}}'}</Code>,{' '}
        <Code>{'{{.schema}}'}</Code>, <Code>{'{{.metadata.x}}'}</Code> and any field of the row —
        which wins over the envelope when the names collide. A rendered recipient containing commas
        expands into several addresses.
      </Text>

      {channel === 'email' && (
        <>
          <FormRow cols={1}>
            <TextInput
              label="To"
              placeholder="{{.email}}"
              value={config.to || ''}
              onChange={(e) => updateConfig('to', e.currentTarget.value)}
              description="Comma-separated."
              required
            />
          </FormRow>

          <FormRow cols={2}>
            <TextInput
              label="Cc"
              placeholder="ops@example.com"
              value={config.cc || ''}
              onChange={(e) => updateConfig('cc', e.currentTarget.value)}
            />
            <TextInput
              label="Bcc"
              placeholder="archive@example.com"
              value={config.bcc || ''}
              onChange={(e) => updateConfig('bcc', e.currentTarget.value)}
              description="Blind: the gateway keeps these off the message headers."
            />
          </FormRow>

          <FormRow cols={1}>
            <TextInput
              label="Subject"
              placeholder="Order {{.id}} confirmed"
              value={config.subject || ''}
              onChange={(e) => updateConfig('subject', e.currentTarget.value)}
            />
          </FormRow>

          <Divider my="xs" label="Body" labelPosition="left" />

          <FormRow cols={1}>
            <TextInput
              label="Template ID"
              placeholder="Leave blank to use the bodies below"
              value={config.template_id || ''}
              onChange={(e) => updateConfig('template_id', e.currentTarget.value)}
              description="Renders a template stored in the gateway, with the message as its data. The subject comes from the template unless you set one above. Templated — {{.kind}} picks the template per row; a rendering that is empty is refused rather than falling back to the bodies."
            />
          </FormRow>

          <Textarea
            label="HTML body"
            placeholder="<p>Thanks, {{.name}}.</p>"
            value={config.html || ''}
            onChange={(e) => updateConfig('html', e.currentTarget.value)}
            autosize
            minRows={3}
            maxRows={12}
          />

          <Textarea
            label="Text body"
            placeholder="Thanks, {{.name}}."
            value={config.text || ''}
            onChange={(e) => updateConfig('text', e.currentTarget.value)}
            description="Send both when you can — the text part is what recipients with images off, screen readers and spam filters read."
            autosize
            minRows={2}
            maxRows={8}
          />
        </>
      )}
      {channel === 'push' && <PanmailPushFields config={config} updateConfig={updateConfig} />}
      {channel === 'whatsapp' && <PanmailWhatsAppFields config={config} updateConfig={updateConfig} />}
      {channel !== 'email' && (
        <Textarea
          label="Webhook metadata"
          placeholder={'{"order": "{{.id}}"}'}
          value={config.metadata_json || ''}
          onChange={(e) => updateConfig('metadata_json', e.currentTarget.value)}
          description="A JSON object of strings, echoed back in every webhook for this send — how a delivery report finds the row that caused it."
          error={metadataProblem || undefined}
          autosize
          minRows={1}
          maxRows={6}
          styles={{ input: { fontFamily: 'var(--mantine-font-family-monospace)' } }}
        />
      )}

      <Divider my="xs" label="Delivery" labelPosition="left" />

      <FormRow cols={channel === 'email' ? 2 : 1}>
        <TextInput
          label="Timeout"
          placeholder="30s"
          value={config.timeout || ''}
          onChange={(e) => updateConfig('timeout', e.currentTarget.value)}
          description="Bounds a single send. A Go duration; blank uses 30s."
        />
        {channel === 'email' && (
          <NumberInput
            label="Rate-limit retries"
            placeholder="0"
            min={0}
            value={config.rate_limit_retries === undefined || config.rate_limit_retries === ''
              ? ''
              : Number(config.rate_limit_retries)}
            onChange={(value) => updateConfig('rate_limit_retries', value === '' ? '' : String(value))}
            description="Waits out this many rate-limit refusals inside one write, for as long as the gateway asks. A full backlog is never waited out — it carries no delay."
          />
        )}
      </FormRow>

      <Divider my="xs" label="Duplicate suppression" labelPosition="left" />

      {channel === 'email' ? (
        <Alert icon={<IconAlertTriangle size="1rem" />} color="yellow" variant="light">
          When a send fails without an answer — a timeout, a dropped connection — nobody knows
          whether the mail went. With this on, the claim is kept and the retry is suppressed rather
          than mailing the recipient twice, and the same key is sent to the gateway, which (from
          v2.0.0) answers a repeat with the message it already took. With it off, the retry may
          deliver a second copy.
        </Alert>
      ) : (
        <Text size="xs" c="dimmed">
          The gateway already answers a repeated key with the first send, so a retry is safe without this. Turning it on
          also keeps a local record, so a send whose outcome is unknown is not even asked again.
        </Text>
      )}

      <Switch
        label="Suppress duplicate sends"
        checked={idempotent}
        onChange={(e) => updateConfig('enable_idempotency', e.currentTarget.checked ? 'true' : 'false')}
      />

      {idempotent && (
        <>
          <FormRow cols={2}>
            <TextInput
              label="Key template"
              placeholder="{{.id}}"
              value={config.idempotency_key_template || ''}
              onChange={(e) => updateConfig('idempotency_key_template', e.currentTarget.value)}
              description="Blank derives the key from the rendered recipients, subject and body."
            />
            <TextInput
              label="Retention"
              placeholder="720h"
              value={config.idempotency_ttl || ''}
              onChange={(e) => updateConfig('idempotency_ttl', e.currentTarget.value)}
              description="Go duration. Blank keeps every claim forever; a claim dropped early is a mail that can be sent again."
            />
          </FormRow>

          <FormRow cols={1}>
            <NumberInput
              label="Transport retries"
              placeholder="0"
              min={0}
              max={10}
              value={config.transport_retries === undefined || config.transport_retries === ''
                ? ''
                : Number(config.transport_retries)}
              onChange={(value) => updateConfig('transport_retries', value === '' ? '' : String(value))}
              description="Asks the gateway again this many times when a send's outcome is unknown, under the same key. Only for a gateway at v2.0.0 or later — an older one ignores the key, so asking again sends a second copy."
            />
          </FormRow>

          <FormRow cols={2}>
            <TextInput
              label="Namespace"
              placeholder="acme"
              value={config.idempotency_namespace || ''}
              onChange={(e) => updateConfig('idempotency_namespace', e.currentTarget.value)}
              description="Separates the claim table from other panmail sinks sharing the database."
            />
            <TextInput
              label="Store DSN"
              placeholder="Leave blank for the local hermod.db"
              value={config.idempotency_dsn || ''}
              onChange={(e) => updateConfig('idempotency_dsn', e.currentTarget.value)}
              description="SQLite. Must outlive the worker, or every restart forgets what it sent."
            />
          </FormRow>
        </>
      )}
    </Stack>
  );
}
