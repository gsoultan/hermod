import { useState } from 'react';
import { SegmentedControl, Textarea } from '@mantine/core';
import { TextInput } from '@/components/shared/ReferenceInputs';
import { IconAdjustmentsHorizontal, IconBell, IconTarget } from '@tabler/icons-react';
import { FormRow } from '@/components/common/FormRow';
import { PanmailChoice } from './PanmailChoice';
import { PanmailSection } from './PanmailSection';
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
    <>
      <PanmailSection
        icon={<IconTarget size="1rem" />}
        title="Audience"
        hint="FCM takes exactly one target: device tokens, a topic, or a condition over topics."
      >
        <SegmentedControl
          aria-label="Push target"
          fullWidth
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
              description="FCM registration tokens, comma-separated."
              required
            />
            <PanmailChoice
              label="Platform"
              placeholder="Not stated"
              options={['Android', 'iOS', 'Web']}
              value={config.push_platform}
              onChange={(v) => updateConfig('push_platform', v)}
              description="Reported in delivery events, or {{.platform}}."
            />
          </FormRow>
        )}
        {target === 'topic' && (
          <TextInput
            label="Topic name"
            placeholder="orders-{{.region}}"
            value={config.push_topic || ''}
            onChange={(e) => updateConfig('push_topic', e.currentTarget.value)}
            description="Every device subscribed to this topic gets the push. An empty rendering is refused, not sent."
            required
          />
        )}
        {target === 'condition' && (
          <TextInput
            label="Condition expression"
            placeholder="'orders' in topics && 'vip' in topics"
            value={config.push_condition || ''}
            onChange={(e) => updateConfig('push_condition', e.currentTarget.value)}
            description="Combines up to five topics with && and ||."
            required
          />
        )}
      </PanmailSection>

      <PanmailSection
        icon={<IconBell size="1rem" />}
        title="Notification"
        hint="A push needs a title, a body or app data. Without a title and body it is a silent, data-only push."
      >
        <FormRow cols={2}>
          <TextInput
            label="Title"
            placeholder="Order {{.id}} shipped"
            value={config.push_title || ''}
            onChange={(e) => updateConfig('push_title', e.currentTarget.value)}
            description="The notification's headline."
          />
          <TextInput
            label="Image URL"
            placeholder="https://cdn.example.com/{{.sku}}.png"
            value={config.push_image_url || ''}
            onChange={(e) => updateConfig('push_image_url', e.currentTarget.value)}
            description="Shown with the notification."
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
          description="A JSON object of strings for the app. Each value is rendered on its own, so a quote in a row cannot break the JSON."
          error={dataProblem || undefined}
          autosize
          minRows={2}
          maxRows={8}
          styles={{
            input: { fontFamily: 'var(--mantine-font-family-monospace)' },
          }}
        />
      </PanmailSection>

      <PanmailSection
        icon={<IconAdjustmentsHorizontal size="1rem" />}
        title="Push options"
        hint="All optional; each can be a variable or a secret. A retry is answered with the first push, never sent twice."
      >
        <FormRow cols={2}>
          <TextInput
            label="Recipient ID"
            placeholder="{{.user_id}}"
            value={config.push_recipient_id || ''}
            onChange={(e) => updateConfig('push_recipient_id', e.currentTarget.value)}
            description="Yours; echoed in every push webhook."
          />
          <TextInput
            label="Collapse key"
            placeholder="order-{{.id}}"
            value={config.push_collapse_key || ''}
            onChange={(e) => updateConfig('push_collapse_key', e.currentTarget.value)}
            description="A newer push replaces one still waiting."
          />
        </FormRow>
        <FormRow cols={2}>
          <TextInput
            label="Time to live"
            placeholder="1h"
            value={config.push_ttl || ''}
            onChange={(e) => updateConfig('push_ttl', e.currentTarget.value)}
            description="Whole seconds: 1h, or 3600 from the row."
          />
          <PanmailChoice
            label="Android priority"
            placeholder="Provider's default"
            options={['Normal', 'High']}
            value={config.push_android_priority}
            onChange={(v) => updateConfig('push_android_priority', v)}
            description="High wakes a sleeping phone at once."
          />
        </FormRow>
        <FormRow cols={2}>
          <TextInput
            label="Sound"
            placeholder="default"
            value={config.push_sound || ''}
            onChange={(e) => updateConfig('push_sound', e.currentTarget.value)}
            description="default, or a sound the app bundles."
          />
          <TextInput
            label="Android channel ID"
            placeholder="orders"
            value={config.push_android_channel_id || ''}
            onChange={(e) => updateConfig('push_android_channel_id', e.currentTarget.value)}
            description="The app's notification channel."
          />
        </FormRow>
      </PanmailSection>
    </>
  );
}
