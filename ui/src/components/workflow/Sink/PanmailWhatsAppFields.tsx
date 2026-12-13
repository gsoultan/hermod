import { Badge, Group, Paper, Stack, Text, Textarea } from '@mantine/core';
import { TextInput } from '@/components/shared/ReferenceInputs';
import { IconSend, IconTemplate, IconUsers } from '@tabler/icons-react';
import { FormRow } from '@/components/common/FormRow';
import { PanmailChoice } from './PanmailChoice';
import { PanmailSection } from './PanmailSection';
import { jsonShapeProblem, templateValues } from './panmailJson';

interface Props {
  config: any;
  updateConfig: (key: string, value: any) => void;
}

const MEDIA_HEADERS = ['IMAGE', 'VIDEO', 'DOCUMENT'];

/** A templated header format may be any of them, so its fields all show. */
const isTemplate = (v: string) => v.includes('{{');

const MONO = { input: { fontFamily: 'var(--mantine-font-family-monospace)' } };

/**
 * The WhatsApp half of the panmail sink: one approved template per message, to
 * one number or several, sent from a WhatsApp number of the gateway's. Keys
 * match `panmailChannelConfig` in `internal/factory/panmail_channels.go`.
 */
export function PanmailWhatsAppFields({ config, updateConfig }: Props) {
  const values = templateValues(config.whatsapp_values);
  const header = String(config.whatsapp_header_format || '')
    .trim()
    .toUpperCase();
  const buttonsProblem = jsonShapeProblem(config.whatsapp_buttons_json, 'array');
  const media = MEDIA_HEADERS.includes(header) || isTemplate(header);

  return (
    <>
      <PanmailSection
        icon={<IconTemplate size="1rem" />}
        title="Template"
        hint="An approved template of the sending number. Every field here can be a variable or a secret (the key button inserts one)."
      >
        <FormRow cols={2}>
          <TextInput
            label="Template ID"
            placeholder="order_receipt"
            value={config.whatsapp_template_id || ''}
            onChange={(e) => updateConfig('whatsapp_template_id', e.currentTarget.value)}
            description="Can be a variable, such as {{.template}}."
            required
          />
          <TextInput
            label="Language"
            placeholder="id"
            value={config.whatsapp_language || ''}
            onChange={(e) => updateConfig('whatsapp_language', e.currentTarget.value)}
            description="Blank takes the template's own, or {{.lang}}."
          />
        </FormRow>
        <FormRow cols={2}>
          <PanmailChoice
            label="Header format"
            placeholder="No header values"
            options={['Image', 'Video', 'Document', 'Text']}
            value={config.whatsapp_header_format}
            onChange={(v) => updateConfig('whatsapp_header_format', v)}
            description="When the header takes a value, or {{.header}}."
          />
          {media ? (
            <TextInput
              label="Header media URL"
              placeholder="https://files.example.com/{{.invoice}}.pdf"
              value={config.whatsapp_header_url || ''}
              onChange={(e) => updateConfig('whatsapp_header_url', e.currentTarget.value)}
              description="A public URL the provider fetches."
            />
          ) : (
            <div />
          )}
        </FormRow>
        {(header === 'DOCUMENT' || isTemplate(header)) && (
          <TextInput
            label="File name"
            placeholder="Invoice {{.invoice}}.pdf"
            value={config.whatsapp_header_filename || ''}
            onChange={(e) => updateConfig('whatsapp_header_filename', e.currentTarget.value)}
            description="What the customer sees the document called. Documents only."
          />
        )}
        <Textarea
          label="Buttons"
          placeholder={'[{"index": "0", "type": "url", "value": "{{.tracking_code}}"}]'}
          value={config.whatsapp_buttons_json || ''}
          onChange={(e) => updateConfig('whatsapp_buttons_json', e.currentTarget.value)}
          description="A JSON array; index, type and value can each be a variable. A button whose value renders empty is left out."
          error={buttonsProblem || undefined}
          autosize
          minRows={1}
          maxRows={6}
          styles={MONO}
        />
      </PanmailSection>

      <PanmailSection
        icon={<IconUsers size="1rem" />}
        title="Recipients and values"
        hint="Numbers in international form, such as 6281234567890; +, spaces and dashes are fine."
      >
        <FormRow cols={2}>
          <TextInput
            label="Numbers"
            placeholder="{{.phone}}"
            value={config.whatsapp_to || ''}
            onChange={(e) => updateConfig('whatsapp_to', e.currentTarget.value)}
            description="Comma-separated."
            required
          />
          <TextInput
            label="Customer name"
            placeholder="{{.name}}"
            value={config.whatsapp_name || ''}
            onChange={(e) => updateConfig('whatsapp_name', e.currentTarget.value)}
            description="Sent with every number."
          />
        </FormRow>
        <Textarea
          label="Template values"
          placeholder={'{{.name}}\n{{.order_id}}\n{{.total}}'}
          value={config.whatsapp_values || ''}
          onChange={(e) => updateConfig('whatsapp_values', e.currentTarget.value)}
          description="One per line, in order: line one fills {{1}}, line two {{2}}. Line breaks inside a value are folded, because WhatsApp refuses them."
          autosize
          minRows={3}
          maxRows={10}
          styles={MONO}
        />
        {values.length > 0 && (
          <Paper withBorder radius="sm" p="sm" bg="var(--mantine-color-default-hover)">
            <Stack gap={6} aria-label="How the values fill the template">
              {values.map((v, i) => (
                <Group key={i} gap="sm" wrap="nowrap">
                  <Badge variant="light" radius="sm" size="sm" w={44} style={{ textTransform: 'none', flexShrink: 0 }}>
                    {`{{${i + 1}}}`}
                  </Badge>
                  <Text size="xs" ff="monospace" truncate c={v.trim() ? undefined : 'red'}>
                    {v.trim() || '(empty — WhatsApp refuses an empty value)'}
                  </Text>
                </Group>
              ))}
            </Stack>
          </Paper>
        )}
      </PanmailSection>

      <PanmailSection
        icon={<IconSend size="1rem" />}
        title="Send options"
        hint="Both can be variables. A retry is answered with the first send, never sent twice."
      >
        <FormRow cols={2}>
          <PanmailChoice
            label="Mode"
            placeholder="Direct"
            options={['Direct', 'Bulk']}
            value={config.whatsapp_mode}
            onChange={(v) => updateConfig('whatsapp_mode', v)}
            description="Bulk is one broadcast, at most one per five minutes."
          />
          <TextInput
            label="Send name"
            placeholder="Receipts {{.date}}"
            value={config.whatsapp_send_name || ''}
            onChange={(e) => updateConfig('whatsapp_send_name', e.currentTarget.value)}
            description="For finding the send in the gateway later."
          />
        </FormRow>
      </PanmailSection>
    </>
  );
}
