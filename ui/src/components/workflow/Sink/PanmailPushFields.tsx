import { useState } from 'react';
import { Code, Divider, Select, SegmentedControl, Stack, Text, Textarea } from '@mantine/core';
import { TextInput } from '@/components/shared/ReferenceInputs';
import { FormRow } from '@/components/common/FormRow';
import { jsonShapeProblem } from './panmailJson';

interface Props {
  config: any;
  updateConfig: (key: string, value: any) => void;
}

type Target = 'tokens' | 'topic' | 'condition';

const TARGET_KEY: Record<Target, string> = {
  tokens: 'push_tokens',
  topic: 'push_topic',
  condition: 'push_condition',
};

/** The target a saved sink already has; device tokens when it has none yet. */
function savedTarget(config: any): Target {
  if ((config.push_topic ?? '').trim()) return 'topic';
  if ((config.push_condition ?? '').trim()) return 'condition';
  return 'tokens';
}

/**
 * The push half of the panmail sink: one FCM notification per message, sent
 * through the gateway's push provider. Keys match `panmailChannelConfig` in
 * `internal/factory/panmail_channels.go`.
 */
export function PanmailPushFields({ config, updateConfig }: Props) {
  // Component state seeded from the config, not derived from it: derived, an
  // empty topic would snap the picker back to tokens and a topic could never be
  // typed (the same trap the FCM sink fell into).
  const [target, setTarget] = useState<Target>(() => savedTarget(config));
  const dataProblem = jsonShapeProblem(config.push_data_json, 'object');

  const pickTarget = (next: Target) => {
    // FCM takes exactly one target and the sink refuses two at save, so the
    // ones left behind are cleared rather than kept out of sight.
    (Object.keys(TARGET_KEY) as Target[])
      .filter((t) => t !== next && (config[TARGET_KEY[t]] ?? '') !== '')
      .forEach((t) => updateConfig(TARGET_KEY[t], ''));
    setTarget(next);
  };

  return (
    <Stack gap="md">
      <Divider my="xs" label="Send to" labelPosition="left" />
      <SegmentedControl
        aria-label="Push target"
        value={target}
        onChange={(v) => pickTarget(v as Target)}
        data={[
          { value: 'tokens', label: 'Devices' },
          { value: 'topic', label: 'Topic' },
          { value: 'condition', label: 'Condition' },
        ]}
      />
      {target === 'tokens' && (
        <FormRow cols={2}>
          <TextInput
            label="Device tokens"
            placeholder="{{.fcm_token}}"
            value={config.push_tokens || ''}
            onChange={(e) => updateConfig('push_tokens', e.currentTarget.value)}
            description="FCM registration tokens, comma-separated. A field holding several tokens becomes several devices. The tokens are never put in the app data."
            required
          />
          <Select
            label="Platform"
            placeholder="Not stated"
            clearable
            value={config.push_platform || null}
            onChange={(v) => updateConfig('push_platform', v ?? '')}
            data={[
              { value: 'android', label: 'Android' },
              { value: 'ios', label: 'iOS' },
              { value: 'web', label: 'Web' },
            ]}
            description="Reported back in delivery events; FCM does not need it."
          />
        </FormRow>
      )}
      {target === 'topic' && (
        <TextInput
          label="Topic name"
          placeholder="orders-{{.region}}"
          value={config.push_topic || ''}
          onChange={(e) => updateConfig('push_topic', e.currentTarget.value)}
          description="Every device subscribed to this topic gets the push. A rendering that is empty is refused, not sent."
          required
        />
      )}
      {target === 'condition' && (
        <TextInput
          label="Condition expression"
          placeholder="'orders' in topics && 'vip' in topics"
          value={config.push_condition || ''}
          onChange={(e) => updateConfig('push_condition', e.currentTarget.value)}
          description="An FCM topic condition, combining up to five topics with && and ||."
          required
        />
      )}

      <Divider my="xs" label="Notification" labelPosition="left" />
      <FormRow cols={2}>
        <TextInput
          label="Title"
          placeholder="Order {{.id}} shipped"
          value={config.push_title || ''}
          onChange={(e) => updateConfig('push_title', e.currentTarget.value)}
          description="The notification's headline. Blank sends a data-only push."
        />
        <TextInput
          label="Image URL"
          placeholder="https://cdn.example.com/{{.sku}}.png"
          value={config.push_image_url || ''}
          onChange={(e) => updateConfig('push_image_url', e.currentTarget.value)}
          description="A picture FCM fetches and shows with the notification."
        />
      </FormRow>
      <Textarea
        label="Body"
        placeholder="Arriving {{.eta}}"
        value={config.push_body || ''}
        onChange={(e) => updateConfig('push_body', e.currentTarget.value)}
        autosize
        minRows={2}
        maxRows={6}
      />
      <Textarea
        label="App data"
        placeholder={'{"order": "{{.id}}", "screen": "orders"}'}
        value={config.push_data_json || ''}
        onChange={(e) => updateConfig('push_data_json', e.currentTarget.value)}
        description={
          <>
            A JSON object of strings for the app. Each value is a template rendered on its own, so a row value with a
            quote in it cannot break the JSON. A push needs a title, a body or data.
          </>
        }
        error={dataProblem || undefined}
        autosize
        minRows={2}
        maxRows={8}
        styles={{ input: { fontFamily: 'var(--mantine-font-family-monospace)' } }}
      />

      <Divider my="xs" label="Delivery options" labelPosition="left" />
      <FormRow cols={2}>
        <TextInput
          label="Recipient ID"
          placeholder="{{.user_id}}"
          value={config.push_recipient_id || ''}
          onChange={(e) => updateConfig('push_recipient_id', e.currentTarget.value)}
          description="Yours, such as a user id. It comes back in every push webhook."
        />
        <TextInput
          label="Collapse key"
          placeholder="order-{{.id}}"
          value={config.push_collapse_key || ''}
          onChange={(e) => updateConfig('push_collapse_key', e.currentTarget.value)}
          description="A newer push with the same key replaces one still waiting."
        />
      </FormRow>
      <FormRow cols={2}>
        <TextInput
          label="Time to live"
          placeholder="1h"
          value={config.push_ttl || ''}
          onChange={(e) => updateConfig('push_ttl', e.currentTarget.value)}
          description="How long FCM keeps trying to reach a device, in whole seconds, as a Go duration. Blank takes the provider's."
        />
        <Select
          label="Android priority"
          placeholder="Provider's default"
          clearable
          value={config.push_android_priority || null}
          onChange={(v) => updateConfig('push_android_priority', v ?? '')}
          data={[
            { value: 'normal', label: 'Normal' },
            { value: 'high', label: 'High — wakes the device' },
          ]}
          description="High delivers at once, even to a sleeping phone; use it for what the user must see now."
        />
      </FormRow>
      <FormRow cols={2}>
        <TextInput
          label="Sound"
          placeholder="default"
          value={config.push_sound || ''}
          onChange={(e) => updateConfig('push_sound', e.currentTarget.value)}
          description={
            <>
              <Code>default</Code>, or a sound the app bundles.
            </>
          }
        />
        <TextInput
          label="Android channel ID"
          placeholder="orders"
          value={config.push_android_channel_id || ''}
          onChange={(e) => updateConfig('push_android_channel_id', e.currentTarget.value)}
          description="The notification channel the app created for this kind of push."
        />
      </FormRow>
      <Text size="xs" c="dimmed">
        Every push carries an idempotency key, which the gateway needs. It is derived from the message, so a retry is
        answered with the first push rather than sent twice.
      </Text>
    </Stack>
  );
}
