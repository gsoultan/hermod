import { Badge, Divider, Group, Select, SegmentedControl, Stack, Text, Textarea } from '@mantine/core';
import { TextInput } from '@/components/shared/ReferenceInputs';
import { FormRow } from '@/components/common/FormRow';
import { jsonShapeProblem, templateValues } from './panmailJson';

interface Props {
  config: any;
  updateConfig: (key: string, value: any) => void;
}

const MEDIA_HEADERS = ['IMAGE', 'VIDEO', 'DOCUMENT'];

/**
 * The WhatsApp half of the panmail sink: one approved template per message, to
 * one number or several, sent from a WhatsApp number of the gateway's. Keys
 * match `panmailChannelConfig` in `internal/factory/panmail_channels.go`.
 */
export function PanmailWhatsAppFields({ config, updateConfig }: Props) {
  const values = templateValues(config.whatsapp_values);
  const header = config.whatsapp_header_format || '';
  const buttonsProblem = jsonShapeProblem(config.whatsapp_buttons_json, 'array');

  return (
    <Stack gap="md">
      <Divider my="xs" label="Template" labelPosition="left" />
      <FormRow cols={2}>
        <TextInput
          label="Template ID"
          placeholder="order_receipt"
          value={config.whatsapp_template_id || ''}
          onChange={(e) => updateConfig('whatsapp_template_id', e.currentTarget.value)}
          description="An approved template of the sending number, as the gateway stores it. WhatsApp only delivers templates to someone who has not written first."
          required
        />
        <TextInput
          label="Language"
          placeholder="id"
          value={config.whatsapp_language || ''}
          onChange={(e) => updateConfig('whatsapp_language', e.currentTarget.value)}
          description="The template's language code. Blank takes the template's own."
        />
      </FormRow>

      <Divider my="xs" label="Send to" labelPosition="left" />
      <FormRow cols={2}>
        <TextInput
          label="Numbers"
          placeholder="{{.phone}}"
          value={config.whatsapp_to || ''}
          onChange={(e) => updateConfig('whatsapp_to', e.currentTarget.value)}
          description="In international form, such as 6281234567890; +, spaces and dashes are fine. Comma-separated."
          required
        />
        <TextInput
          label="Customer name"
          placeholder="{{.name}}"
          value={config.whatsapp_name || ''}
          onChange={(e) => updateConfig('whatsapp_name', e.currentTarget.value)}
          description="Sent with every number, on one line."
        />
      </FormRow>

      <Textarea
        label="Template values"
        placeholder={'{{.name}}\n{{.order_id}}\n{{.total}}'}
        value={config.whatsapp_values || ''}
        onChange={(e) => updateConfig('whatsapp_values', e.currentTarget.value)}
        description="One per line, in order: the first line fills {{1}}, the second {{2}}. Exactly as many as the template has. Line breaks and runs of spaces inside a value are folded, because WhatsApp refuses them."
        autosize
        minRows={3}
        maxRows={10}
        styles={{ input: { fontFamily: 'var(--mantine-font-family-monospace)' } }}
      />
      {values.length > 0 && (
        <Stack gap={4} aria-label="How the values fill the template">
          {values.map((v, i) => (
            <Group key={i} gap="xs" wrap="nowrap">
              <Badge variant="light" radius="sm" size="sm" style={{ textTransform: 'none' }}>
                {`{{${i + 1}}}`}
              </Badge>
              <Text size="xs" ff="monospace" truncate>
                {v.trim() || '(empty — WhatsApp refuses an empty value)'}
              </Text>
            </Group>
          ))}
        </Stack>
      )}

      <Divider my="xs" label="Header and buttons" labelPosition="left" />
      <FormRow cols={2}>
        <Select
          label="Header format"
          placeholder="No header values"
          clearable
          value={header || null}
          onChange={(v) => updateConfig('whatsapp_header_format', v ?? '')}
          data={[
            { value: 'IMAGE', label: 'Image' },
            { value: 'VIDEO', label: 'Video' },
            { value: 'DOCUMENT', label: 'Document' },
            { value: 'TEXT', label: 'Text' },
          ]}
          description="Only when the template's header takes a value."
        />
        {MEDIA_HEADERS.includes(header) ? (
          <TextInput
            label="Header media URL"
            placeholder="https://files.example.com/{{.invoice}}.pdf"
            value={config.whatsapp_header_url || ''}
            onChange={(e) => updateConfig('whatsapp_header_url', e.currentTarget.value)}
          />
        ) : (
          <div />
        )}
      </FormRow>
      {header === 'DOCUMENT' && (
        <TextInput
          label="File name"
          placeholder="Invoice {{.invoice}}.pdf"
          value={config.whatsapp_header_filename || ''}
          onChange={(e) => updateConfig('whatsapp_header_filename', e.currentTarget.value)}
          description="What the customer sees the document called."
        />
      )}
      <Textarea
        label="Buttons"
        placeholder={'[{"index": "0", "type": "url", "value": "{{.tracking_code}}"}]'}
        value={config.whatsapp_buttons_json || ''}
        onChange={(e) => updateConfig('whatsapp_buttons_json', e.currentTarget.value)}
        description="For a template with buttons: the variable part of each, as a JSON array. Each value is a template."
        error={buttonsProblem || undefined}
        autosize
        minRows={1}
        maxRows={6}
        styles={{ input: { fontFamily: 'var(--mantine-font-family-monospace)' } }}
      />

      <Divider my="xs" label="Delivery options" labelPosition="left" />
      <FormRow cols={2}>
        <Stack gap={4}>
          <Text size="sm" fw={500} id="whatsapp-mode-label">
            Mode
          </Text>
          <SegmentedControl
            aria-labelledby="whatsapp-mode-label"
            value={config.whatsapp_mode === 'bulk' ? 'bulk' : 'direct'}
            onChange={(v) => updateConfig('whatsapp_mode', v)}
            data={[
              { value: 'direct', label: 'Direct' },
              { value: 'bulk', label: 'Bulk broadcast' },
            ]}
          />
          <Text size="xs" c="dimmed">
            Direct sends to each number in turn. Bulk is one broadcast for thousands of numbers, and the provider
            takes one every five minutes.
          </Text>
        </Stack>
        <TextInput
          label="Send name"
          placeholder="Receipts {{.date}}"
          value={config.whatsapp_send_name || ''}
          onChange={(e) => updateConfig('whatsapp_send_name', e.currentTarget.value)}
          description="For finding the send in the gateway later."
        />
      </FormRow>
      <Text size="xs" c="dimmed">
        Every send carries an idempotency key, which the gateway needs. It is derived from the message, so a retry is
        answered with the first send rather than messaging the customer twice.
      </Text>
    </Stack>
  );
}
