import { Code, Fieldset, NumberInput, PasswordInput, Stack, Switch, Text, TextInput, Textarea } from '@mantine/core';
import { FormRow } from '@/components/common/FormRow';
import { FormEmbedSettings } from './FormEmbedSettings';

interface FormSourceSettingsProps {
  config: Record<string, any>;
  updateConfig: (key: string, value: any) => void;
}

/** The form's slug: the part of its path after /api/forms/, as the server reads it (form.CanonicalPath). */
export const formSlug = (path: unknown) =>
  String(path ?? '').trim().replace(/^\/+|\/+$/g, '').replace(/^api\/forms\/?/, '') || 'default';

/** A config value as a number input shows it: blank when unset. */
const num = (v: unknown, scale = 1) => (v === undefined || v === '' || v === null || Number.isNaN(Number(v)) ? '' : Number(v) / scale);
/** A number input's value as the string the server reads, or '' to clear it. */
const str = (v: string | number, scale = 1) => (v === '' ? '' : String(Math.round(Number(v) * scale)));

/**
 * What a form does after it is sent, and how it keeps out spam and oversized
 * posts. Every key here is read by internal/forms/transport/http; the server
 * applies its own defaults to the ones left blank.
 */
export function FormSourceSettings({ config, updateConfig }: FormSourceSettingsProps) {
  const link = `${typeof window === 'undefined' ? '' : window.location.origin}/forms/${formSlug(config.path)}`;
  const protectionOn = config.bot_protection !== 'false' && config.bot_protection !== false;

  return (
    <Stack gap="md">
      <Text size="sm">
        Public link: <Code>{link}</Code>
      </Text>

      <FormEmbedSettings config={config} updateConfig={updateConfig} />

      <Fieldset radius="md" legend="After sending">
        <Stack gap="sm">
          <TextInput
            label="Button text"
            placeholder="Submit"
            value={config.submit_label ?? ''}
            onChange={(e) => updateConfig('submit_label', e.currentTarget.value)}
          />
          <Textarea
            label="Thank-you message"
            placeholder="Your submission has been received."
            autosize
            minRows={2}
            value={config.success_message ?? ''}
            onChange={(e) => updateConfig('success_message', e.currentTarget.value)}
          />
          <TextInput
            label="Or go to this page"
            description="Leave empty to show the thank-you message."
            placeholder="https://example.com/thanks"
            value={config.redirect_url ?? ''}
            onChange={(e) => updateConfig('redirect_url', e.currentTarget.value)}
          />
        </Stack>
      </Fieldset>

      <Fieldset radius="md" legend="Spam protection">
        <Stack gap="sm">
          <Switch
            label="Hidden trap field and time check"
            description="Refuses a form a bot filled in, or one sent faster than a person could."
            checked={protectionOn}
            onChange={(e) => updateConfig('bot_protection', e.currentTarget.checked ? 'true' : 'false')}
          />
          <Switch
            label="Only accept sends from the form itself"
            description="Refuses posts a script makes straight to the form's address, which skip the time check. Turn off only if your own server posts to this form."
            disabled={!protectionOn}
            checked={protectionOn && config.allow_direct_posts !== 'true'}
            onChange={(e) => updateConfig('allow_direct_posts', e.currentTarget.checked ? '' : 'true')}
          />
          <FormRow>
            <NumberInput
              label="Fastest a person can fill it in (seconds)"
              min={0}
              max={600}
              disabled={!protectionOn}
              value={num(config.min_submit_time ?? 2000, 1000)}
              onChange={(v) => updateConfig('min_submit_time', str(v, 1000))}
            />
            <NumberInput
              label="Sends per visitor per hour"
              description="Default 60."
              min={1}
              value={num(config.rate_limit)}
              onChange={(v) => updateConfig('rate_limit', str(v))}
            />
          </FormRow>
          <FormRow>
            <TextInput
              label="Turnstile site key"
              description="Cloudflare Turnstile captcha. Set both keys to turn it on."
              value={config.turnstile_site_key ?? ''}
              onChange={(e) => updateConfig('turnstile_site_key', e.currentTarget.value)}
            />
            <PasswordInput
              label="Turnstile secret key"
              value={config.turnstile_secret ?? ''}
              onChange={(e) => updateConfig('turnstile_secret', e.currentTarget.value)}
            />
          </FormRow>
        </Stack>
      </Fieldset>

      <Fieldset radius="md" legend="Limits">
        <FormRow>
          <NumberInput
            label="Largest submission (MB)"
            description="Files included. Default 10."
            min={1}
            max={100}
            value={num(config.max_submission_mb)}
            onChange={(v) => updateConfig('max_submission_mb', str(v))}
          />
          <NumberInput
            label="Longest text answer (characters)"
            description="For fields that set no length. Default 5000."
            min={1}
            value={num(config.max_text_length)}
            onChange={(v) => updateConfig('max_text_length', str(v))}
          />
        </FormRow>
        <Text size="xs" c="dimmed" mt="sm">
          Always on: answers are checked against each field's rules on the server, keys the form does not ask for are
          dropped, answers are stored as data and shown as text, and uploads are judged by their contents.
        </Text>
      </Fieldset>
    </Stack>
  );
}
