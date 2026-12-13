import { Button, Checkbox, Code, Divider, Group, NumberInput, Paper, PasswordInput, SimpleGrid, Stack, Switch, Text, TextInput, Title } from '@mantine/core';
import { IconAlertTriangle, IconBrandDiscord, IconBrandSlack, IconBrandTelegram, IconBrandWhatsapp, IconDeviceMobileMessage, IconMail, IconMailForward, IconWebhook } from '@tabler/icons-react';

import type { SettingsController } from './useSettingsController';
import { TelegramChatSetup } from '@/components/workflow/Sink/TelegramChatSetup';

/** The "connectivity" tab of Settings. State lives in useSettingsController. */
export function ConnectivityTab({ ctx }: { ctx: SettingsController }) {
  const {
    notifSettings,
    saveNotifMutation,
    setNotifSettings,
    testNotifMutation,
  } = ctx;

  return (
    <>
          <Stack gap="xl">
            <Paper withBorder p="md" radius="md">
              <Group gap="xs" mb="xs">
                <IconAlertTriangle size="1.2rem" color="var(--mantine-color-red-6)" />
                <Title order={4}>Failure alerts</Title>
              </Group>
              <Text size="sm" c="dimmed" mb="md">
                Sent through every channel set up below, once per problem, and listed in Activity › Errors.
              </Text>
              <Stack gap="sm">
                <Switch
                  label="Alert when messages keep failing in a running flow"
                  description="At most once every 15 minutes for each problem."
                  checked={!notifSettings.failure_alerts_off}
                  onChange={(e) => setNotifSettings({ ...notifSettings, failure_alerts_off: !e.currentTarget.checked })}
                />
                {!notifSettings.failure_alerts_off && (
                  <Switch
                    label="Tell me when it recovers"
                    description="After 15 minutes with no new failure."
                    checked={!notifSettings.recovery_alerts_off}
                    onChange={(e) => setNotifSettings({ ...notifSettings, recovery_alerts_off: !e.currentTarget.checked })}
                  />
                )}
              </Stack>
            </Paper>

            <Paper withBorder p="md" radius="md">
              <Group gap="xs" mb="md">
                <IconMail size="1.2rem" color="blue" />
                <Title order={4}>SMTP Configuration</Title>
              </Group>
              <Stack gap="md">
                <Group grow>
                  <TextInput
                    label="SMTP Host"
                    placeholder="smtp.example.com"
                    value={notifSettings.smtp_host}
                    onChange={(e) => setNotifSettings({ ...notifSettings, smtp_host: e.target.value })}
                  />
                  <NumberInput
                    label="SMTP Port"
                    placeholder="587"
                    value={notifSettings.smtp_port}
                    onChange={(val) => setNotifSettings({ ...notifSettings, smtp_port: Number(val) })}
                  />
                </Group>
                <Group grow>
                  <TextInput
                    label="SMTP User"
                    placeholder="user@example.com"
                    value={notifSettings.smtp_user}
                    onChange={(e) => setNotifSettings({ ...notifSettings, smtp_user: e.target.value })}
                  />
                  <PasswordInput
                    label="SMTP Password"
                    placeholder="********"
                    value={notifSettings.smtp_password}
                    onChange={(e) => setNotifSettings({ ...notifSettings, smtp_password: e.target.value })}
                  />
                </Group>
                <Group grow>
                  <TextInput
                    label="From Email"
                    placeholder="hermod@example.com"
                    value={notifSettings.smtp_from}
                    onChange={(e) => setNotifSettings({ ...notifSettings, smtp_from: e.target.value })}
                  />
                  <TextInput
                    label="Default Recipient"
                    placeholder="admin@example.com"
                    value={notifSettings.default_email}
                    onChange={(e) => setNotifSettings({ ...notifSettings, default_email: e.target.value })}
                  />
                </Group>
                <Checkbox
                  label="Use SSL/TLS"
                  checked={notifSettings.smtp_ssl}
                  onChange={(e) => setNotifSettings({ ...notifSettings, smtp_ssl: e.currentTarget.checked })}
                />
                <Checkbox
                  label="Email every dead-lettered message"
                  description="One mail per workflow per minute to the Default Recipient, naming the workflow, the node or sink, the error and up to 10 of the messages, with a link to the Dead Letters page."
                  checked={notifSettings.email_dead_letters}
                  onChange={(e) => setNotifSettings({ ...notifSettings, email_dead_letters: e.currentTarget.checked })}
                />
              </Stack>
            </Paper>

            <Paper withBorder p="md" radius="md">
              <Group gap="xs" mb="xs">
                <IconMailForward size="1.2rem" color="teal" />
                <Title order={4}>Panmail</Title>
              </Group>
              <Text size="sm" c="dimmed" mb="md">
                Sends alerts through a Panmail gateway as email, push notifications and WhatsApp messages — each part below is on once it is filled in. Any field can hold <Code>{'{{secret.NAME}}'}</Code> (a
                global secret) or <Code>{'{{env.NAME}}'}</Code> (the server&apos;s HERMOD_ENV_NAME).
              </Text>
              <Stack gap="md">
                <Group grow>
                  <TextInput
                    label="Gateway URL"
                    placeholder="https://mail.example.com"
                    value={notifSettings.panmail_url}
                    onChange={(e) => setNotifSettings({ ...notifSettings, panmail_url: e.target.value })}
                  />
                  <PasswordInput
                    label="API key"
                    placeholder="{{secret.PANMAIL_API_KEY}}"
                    value={notifSettings.panmail_api_key}
                    onChange={(e) => setNotifSettings({ ...notifSettings, panmail_api_key: e.target.value })}
                  />
                </Group>
                <Group grow>
                  <TextInput
                    label="Provider ID"
                    placeholder="The sending provider, from Panmail's Email Providers page"
                    value={notifSettings.panmail_provider_id}
                    onChange={(e) => setNotifSettings({ ...notifSettings, panmail_provider_id: e.target.value })}
                  />
                  <TextInput
                    label="From"
                    placeholder="alerts@example.com"
                    value={notifSettings.panmail_from}
                    onChange={(e) => setNotifSettings({ ...notifSettings, panmail_from: e.target.value })}
                  />
                </Group>
                <TextInput
                  label="To"
                  placeholder="ops@example.com, oncall@example.com"
                  description="Comma-separated. Leave empty to use the Default Recipient above."
                  value={notifSettings.panmail_to}
                  onChange={(e) => setNotifSettings({ ...notifSettings, panmail_to: e.target.value })}
                />
                <Checkbox
                  label="Mail every dead-lettered message"
                  description="One mail per workflow per minute, naming the workflow, the node or sink, the error and up to 10 of the messages, with a link to the dead-letter queue. The link needs the Base URL on the Platform tab."
                  checked={notifSettings.panmail_dead_letters}
                  onChange={(e) => setNotifSettings({ ...notifSettings, panmail_dead_letters: e.currentTarget.checked })}
                />
                {notifSettings.panmail_dead_letters && (
                  <Checkbox
                    ml="xl"
                    label="Leave message contents out"
                    description="Send the workflow, node and error only, for messages that hold personal or sensitive data."
                    checked={notifSettings.panmail_hide_payload}
                    onChange={(e) => setNotifSettings({ ...notifSettings, panmail_hide_payload: e.currentTarget.checked })}
                  />
                )}

                <Divider
                  mt="xs"
                  labelPosition="left"
                  label={
                    <Group gap={6}>
                      <IconDeviceMobileMessage size="1rem" />
                      <Text size="sm" fw={500}>Push alerts (FCM)</Text>
                    </Group>
                  }
                />
                <Text size="xs" c="dimmed" mt={-8}>
                  Pushes each alert to phones through the gateway&apos;s FCM provider, with the same gateway and key.
                  Fill in the provider and a topic or device tokens to turn it on.
                </Text>
                <Group grow align="flex-start">
                  <TextInput
                    label="Push provider ID"
                    placeholder="From Panmail's Push Providers page"
                    description="The FCM provider holds the Firebase credentials; Hermod never does."
                    value={notifSettings.panmail_push_provider_id ?? ''}
                    onChange={(e) => setNotifSettings({ ...notifSettings, panmail_push_provider_id: e.target.value })}
                  />
                  <TextInput
                    label="Push topic"
                    placeholder="hermod-alerts"
                    description="The on-call app subscribes to it. Used instead of device tokens when both are set."
                    value={notifSettings.panmail_push_topic ?? ''}
                    onChange={(e) => setNotifSettings({ ...notifSettings, panmail_push_topic: e.target.value })}
                  />
                </Group>
                <TextInput
                  label="Device tokens"
                  placeholder="FCM registration tokens, comma-separated"
                  value={notifSettings.panmail_push_tokens ?? ''}
                  onChange={(e) => setNotifSettings({ ...notifSettings, panmail_push_tokens: e.target.value })}
                />

                <Divider
                  mt="xs"
                  labelPosition="left"
                  label={
                    <Group gap={6}>
                      <IconBrandWhatsapp size="1rem" />
                      <Text size="sm" fw={500}>WhatsApp alerts</Text>
                    </Group>
                  }
                />
                <Text size="xs" c="dimmed" mt={-8}>
                  Sends each alert as an approved WhatsApp template with two values: <Code>{'{{1}}'}</Code> is the
                  alert&apos;s title and <Code>{'{{2}}'}</Code> its message, on one line.
                </Text>
                <Group grow align="flex-start">
                  <TextInput
                    label="WhatsApp number ID"
                    placeholder="From Panmail's WhatsApp Numbers page"
                    value={notifSettings.panmail_whatsapp_provider_id ?? ''}
                    onChange={(e) => setNotifSettings({ ...notifSettings, panmail_whatsapp_provider_id: e.target.value })}
                  />
                  <TextInput
                    label="Template ID"
                    placeholder="hermod_alert"
                    value={notifSettings.panmail_whatsapp_template_id ?? ''}
                    onChange={(e) => setNotifSettings({ ...notifSettings, panmail_whatsapp_template_id: e.target.value })}
                  />
                </Group>
                <Group grow align="flex-start">
                  <TextInput
                    label="Template language"
                    placeholder="en"
                    description="Blank takes the template's own."
                    value={notifSettings.panmail_whatsapp_language ?? ''}
                    onChange={(e) => setNotifSettings({ ...notifSettings, panmail_whatsapp_language: e.target.value })}
                  />
                  <TextInput
                    label="WhatsApp numbers"
                    placeholder="6281234567890, 6289876543210"
                    description="International form, comma-separated."
                    value={notifSettings.panmail_whatsapp_to ?? ''}
                    onChange={(e) => setNotifSettings({ ...notifSettings, panmail_whatsapp_to: e.target.value })}
                  />
                </Group>
              </Stack>
            </Paper>

            <Paper withBorder p="md" radius="md">
              <Group gap="xs" mb="md">
                <IconBrandTelegram size="1.2rem" color="blue" />
                <Title order={4}>Telegram</Title>
              </Group>
              <Stack gap="md">
                <TelegramChatSetup
                  token={notifSettings.telegram_token || ''}
                  tokenField={
                    <PasswordInput
                      label="Bot Token"
                      placeholder="123456789:AAH..."
                      value={notifSettings.telegram_token}
                      onChange={(e) => setNotifSettings({ ...notifSettings, telegram_token: e.target.value })}
                    />
                  }
                  chatLabel="Default Chat ID"
                  chatId={notifSettings.telegram_chat_id || ''}
                  // Functional updates: picking a chat writes the chat and clears
                  // the topic in one go, and a copy of this render's settings
                  // in the second write would put back the old chat ID.
                  onChatIdChange={(v) => setNotifSettings((s) => ({ ...s, telegram_chat_id: v }))}
                  topicId={notifSettings.telegram_message_thread_id || ''}
                  onTopicIdChange={(v) => setNotifSettings((s) => ({ ...s, telegram_message_thread_id: v }))}
                />
                <Checkbox
                  label="Send every dead-lettered message to Telegram"
                  description="One message per workflow per minute to the Default Chat ID, with the error and up to 5 of the messages."
                  checked={notifSettings.telegram_dead_letters}
                  onChange={(e) => setNotifSettings({ ...notifSettings, telegram_dead_letters: e.currentTarget.checked })}
                />
                {(notifSettings.email_dead_letters || notifSettings.telegram_dead_letters) && (
                  <Checkbox
                    label="Leave message contents out of email and Telegram alerts"
                    description="Send the workflow, node and error only, for messages that hold personal or sensitive data."
                    checked={notifSettings.dead_letter_hide_payload}
                    onChange={(e) => setNotifSettings({ ...notifSettings, dead_letter_hide_payload: e.currentTarget.checked })}
                  />
                )}
              </Stack>
            </Paper>

            <SimpleGrid cols={2}>
              <Paper withBorder p="md" radius="md">
                <Group gap="xs" mb="md">
                  <IconBrandSlack size="1.2rem" color="red" />
                  <Title order={4}>Slack</Title>
                </Group>
                <TextInput
                  label="Webhook URL"
                  placeholder="https://hooks.slack.com/..."
                  value={notifSettings.slack_webhook}
                  onChange={(e) => setNotifSettings({ ...notifSettings, slack_webhook: e.target.value })}
                />
              </Paper>
              <Paper withBorder p="md" radius="md">
                <Group gap="xs" mb="md">
                  <IconBrandDiscord size="1.2rem" color="indigo" />
                  <Title order={4}>Discord</Title>
                </Group>
                <TextInput
                  label="Webhook URL"
                  placeholder="https://discord.com/api/webhooks/..."
                  value={notifSettings.discord_webhook}
                  onChange={(e) => setNotifSettings({ ...notifSettings, discord_webhook: e.target.value })}
                />
              </Paper>
            </SimpleGrid>

            <Paper withBorder p="md" radius="md">
              <Group gap="xs" mb="md">
                <IconWebhook size="1.2rem" color="gray" />
                <Title order={4}>Generic Webhook</Title>
              </Group>
              <TextInput
                label="Webhook URL"
                placeholder="https://api.example.com/notifications"
                value={notifSettings.webhook_url}
                onChange={(e) => setNotifSettings({ ...notifSettings, webhook_url: e.target.value })}
                description="Hermod will send a POST request with JSON payload when workflow status changes."
              />
            </Paper>

            <Group justify="space-between">
              <Button variant="outline" size="sm" onClick={() => testNotifMutation.mutate()} loading={testNotifMutation.isPending}>
                Send Test Notification
              </Button>
              <Button size="sm" onClick={() => saveNotifMutation.mutate(notifSettings)} loading={saveNotifMutation.isPending}>
                Save Connectivity Settings
              </Button>
            </Group>
          </Stack>
    </>
  );
}
