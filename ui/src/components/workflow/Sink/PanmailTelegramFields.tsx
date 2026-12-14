import { Switch, Textarea } from '@mantine/core';
import { TextInput } from '@/components/shared/ReferenceInputs';
import { IconMessage, IconSend, IconUsers } from '@tabler/icons-react';
import { FormRow } from '@/components/common/FormRow';
import { PanmailChoice } from './PanmailChoice';
import { PanmailSection } from './PanmailSection';

interface Props {
  config: any;
  updateConfig: (key: string, value: any) => void;
}

const MONO = { input: { fontFamily: 'var(--mantine-font-family-monospace)' } };

/** What is wrong with the buttons JSON, or '' (`newTelegramPlan` refuses the same). */
export function telegramButtonsProblem(raw: string | undefined): string {
  if (!raw || !raw.trim()) return '';
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return 'This is not valid JSON yet.';
  }
  return Array.isArray(parsed) && parsed.every(Array.isArray)
    ? ''
    : 'Buttons must be a JSON array of rows, like [[{"text":"Track","url":"https://…/{{.id}}"}]].';
}

/**
 * The Telegram half of the panmail sink: one message per record, through one
 * of the gateway's bots, to one chat or several. The bot is the sink's
 * provider id. Keys match `panmailTelegramConfig` in
 * `internal/factory/panmail_channels.go`.
 */
export function PanmailTelegramFields({ config, updateConfig }: Props) {
  const type = String(config.telegram_type || '')
    .trim()
    .toLowerCase();
  const variable = type.includes('{{');
  const file = variable || (type !== '' && type !== 'text');
  const textLabel = variable ? 'Text or caption' : file ? 'Caption' : 'Text';
  const flag = (checked: boolean) => (checked ? 'true' : 'false');

  return (
    <>
      <PanmailSection
        icon={<IconUsers size="1rem" />}
        title="Recipients"
        hint="Every field here can be a variable or a secret (the key button inserts one). A person has to have started the bot before it can write to them."
      >
        <FormRow cols={2}>
          <TextInput
            label="Chats"
            placeholder="{{.telegram_chat_id}}"
            value={config.telegram_chat_ids || ''}
            onChange={(e) => updateConfig('telegram_chat_ids', e.currentTarget.value)}
            description="Comma-separated chat ids, negative for a group, or @channel."
            required
          />
          <TextInput
            label="Chat name"
            placeholder="{{.name}}"
            value={config.telegram_chat_name || ''}
            onChange={(e) => updateConfig('telegram_chat_name', e.currentTarget.value)}
            description="A label in the gateway's report. Telegram never sees it."
          />
        </FormRow>
      </PanmailSection>

      <PanmailSection
        icon={<IconMessage size="1rem" />}
        title="Message"
        hint="Type and format can be fixed or a variable such as {{.kind}}, checked per message."
      >
        <FormRow cols={2}>
          <PanmailChoice
            label="Type"
            placeholder="Text"
            options={['Text', 'Photo', 'Document', 'Video', 'Audio', 'Voice', 'Animation']}
            value={config.telegram_type}
            onChange={(v) => updateConfig('telegram_type', v)}
            description="A file type sends a file with a caption."
          />
          <PanmailChoice
            label="Format"
            placeholder="Plain"
            options={['Plain', 'HTML', 'MarkdownV2']}
            value={config.telegram_parse_mode}
            onChange={(v) => updateConfig('telegram_parse_mode', v)}
            description="How Telegram reads the text's formatting."
          />
        </FormRow>
        {file && (
          <FormRow cols={2}>
            <TextInput
              label="Media URL"
              placeholder="https://files.example.com/{{.invoice}}.pdf"
              value={config.telegram_media_url || ''}
              onChange={(e) => updateConfig('telegram_media_url', e.currentTarget.value)}
              description="A public https URL Telegram fetches."
            />
            <TextInput
              label="Media ID"
              placeholder="From the gateway's console"
              value={config.telegram_media_id || ''}
              onChange={(e) => updateConfig('telegram_media_id', e.currentTarget.value)}
              description="Or a file uploaded to the gateway. Fill one of the two."
            />
          </FormRow>
        )}
        <Textarea
          label={textLabel}
          placeholder={'Order {{.id}} is on its way.'}
          value={config.telegram_text || ''}
          onChange={(e) => updateConfig('telegram_text', e.currentTarget.value)}
          description="Up to 4096 characters, or 1024 for a caption."
          required={!file}
          autosize
          minRows={3}
          maxRows={10}
        />
        <Textarea
          label="Buttons"
          placeholder={'[[{"text": "Track", "url": "https://shop.example.com/{{.id}}"}]]'}
          value={config.telegram_buttons_json || ''}
          onChange={(e) => updateConfig('telegram_buttons_json', e.currentTarget.value)}
          description="A JSON array of rows; each button has text and a url or callback_data. A button that renders empty is left out."
          error={telegramButtonsProblem(config.telegram_buttons_json) || undefined}
          autosize
          minRows={1}
          maxRows={6}
          styles={MONO}
        />
      </PanmailSection>

      <PanmailSection
        icon={<IconSend size="1rem" />}
        title="Send options"
        hint="A retry is answered with the first send, never sent twice."
      >
        <TextInput
          label="Send name"
          placeholder="Receipts {{.date}}"
          value={config.telegram_send_name || ''}
          onChange={(e) => updateConfig('telegram_send_name', e.currentTarget.value)}
          description="For finding the send in the gateway later."
        />
        <FormRow cols={3}>
          <Switch
            label="Silent"
            description="Arrives without a sound."
            checked={config.telegram_silent === 'true'}
            onChange={(e) => updateConfig('telegram_silent', flag(e.currentTarget.checked))}
          />
          <Switch
            label="Protect content"
            description="Cannot be forwarded or saved."
            checked={config.telegram_protect_content === 'true'}
            onChange={(e) => updateConfig('telegram_protect_content', flag(e.currentTarget.checked))}
          />
          <Switch
            label="No link preview"
            description="For a text's first link."
            checked={config.telegram_disable_link_preview === 'true'}
            onChange={(e) => updateConfig('telegram_disable_link_preview', flag(e.currentTarget.checked))}
          />
        </FormRow>
      </PanmailSection>
    </>
  );
}
