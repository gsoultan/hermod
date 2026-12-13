import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  Badge,
  Code,
  Group,
  Input,
  Paper,
  SegmentedControl,
  Select,
  Stack,
  Text,
  TextInput,
} from '@mantine/core';
import {
  IconBrandTelegram,
  IconBrandWhatsapp,
  IconDeviceMobileMessage,
  IconInfoCircle,
  IconMail,
} from '@tabler/icons-react';
import { apiFetch } from '@/api';
import { FormRow } from '@/components/common/FormRow';
import { useWorkflowStore } from '@/pages/workflows/WorkflowEditor/store/useWorkflowStore';

interface SendRecordConfigProps {
  config: any;
  updateNodeConfig: (id: string, config: any) => void;
  nodeId: string;
}

type Kind = 'email' | 'push' | 'whatsapp' | 'panmail_telegram' | 'telegram';

const KINDS: Record<Kind, { label: string; icon: React.ReactNode; fields: string[] }> = {
  email: { label: 'Email', icon: <IconMail size="0.9rem" />, fields: ['message_id', 'status'] },
  push: { label: 'Push (FCM)', icon: <IconDeviceMobileMessage size="0.9rem" />, fields: ['message_id', 'deliveries'] },
  whatsapp: {
    label: 'WhatsApp',
    icon: <IconBrandWhatsapp size="0.9rem" />,
    fields: ['message_id', 'status', 'deliveries'],
  },
  panmail_telegram: {
    label: 'Telegram',
    icon: <IconBrandTelegram size="0.9rem" />,
    fields: ['message_id', 'deliveries'],
  },
  telegram: {
    label: 'Telegram bot',
    icon: <IconBrandTelegram size="0.9rem" />,
    fields: ['message_id', 'chat_id', 'thread_id', 'date'],
  },
};

/** What a saved connection sends as: a panmail sink's channel, or Telegram. */
export function connectionKind(sink: { type?: string; config?: Record<string, string> }): Kind | null {
  if (sink.type === 'telegram') return 'telegram';
  if (sink.type !== 'panmail') return null;
  const channel = sink.config?.channel;
  if (channel === 'telegram') return 'panmail_telegram';
  return channel === 'push' || channel === 'whatsapp' ? channel : 'email';
}

/**
 * The send-and-record step (send_record in pkg/comm/transformer/lookup): sends
 * the record through a saved panmail or Telegram connection, then writes what
 * the provider answered into a field, so a sink further on can store the
 * message id that every later webhook is keyed by.
 */
export function SendRecordConfig({ config, updateNodeConfig, nodeId }: SendRecordConfigProps) {
  const set = (patch: Record<string, any>) => updateNodeConfig(nodeId, patch);
  const vhost = useWorkflowStore((s) => s.vhost) || '';
  const { data } = useQuery({
    queryKey: ['sinks', vhost],
    queryFn: async () => {
      const vhostParam = vhost && vhost !== 'all' ? `?vhost=${vhost}` : '';
      return (await apiFetch(`/api/sinks${vhostParam}`)).json();
    },
  });

  const connections = useMemo(
    () =>
      ((data as any)?.data || [])
        .map((s: any) => ({ sink: s, kind: connectionKind(s) }))
        .filter((c: { kind: Kind | null }) => c.kind !== null),
    [data],
  );
  const picked = connections.find((c: any) => c.sink.id === config.sinkId);
  const kind: Kind | null = picked?.kind ?? null;
  const target = config.targetField || 'sent';

  return (
    <Stack gap="md">
      <FormRow cols={2}>
        <Select
          label="Send through"
          placeholder={connections.length ? 'Pick a connection' : 'No panmail or Telegram connections yet'}
          searchable
          value={config.sinkId || null}
          onChange={(v) => set({ sinkId: v ?? '' })}
          data={connections.map((c: any) => ({
            value: c.sink.id,
            label: `${c.sink.name} · ${KINDS[c.kind as Kind].label}`,
          }))}
          description="A saved panmail or Telegram connection."
          required
        />
        <TextInput
          label="Write the answer to"
          placeholder="sent"
          value={config.targetField || ''}
          onChange={(e) => set({ targetField: e.currentTarget.value })}
          description="The field later steps and sinks read."
        />
      </FormRow>

      <Input.Wrapper
        label="When the provider refuses"
        description="Fail retries the record and dead-letters it as usual. Record writes the refusal and carries on."
      >
        <SegmentedControl
          mt={6}
          fullWidth
          aria-label="When the provider refuses"
          value={config.onRefusal === 'record' ? 'record' : 'fail'}
          onChange={(v) => set({ onRefusal: v })}
          data={[
            { value: 'fail', label: 'Fail the step' },
            { value: 'record', label: 'Record it and continue' },
          ]}
        />
      </Input.Wrapper>

      <Paper withBorder radius="md" p="md">
        <Stack gap="xs">
          <Group gap="xs">
            <Text size="sm" fw={600}>
              What the next steps get
            </Text>
            {kind && (
              <Badge variant="light" leftSection={KINDS[kind].icon} style={{ textTransform: 'none' }}>
                {KINDS[kind].label}
              </Badge>
            )}
          </Group>
          <Text size="xs" c="dimmed">
            Map these into a sink, for example a PostgreSQL column for <Code>{`{{.${target}.message_id}}`}</Code>.
          </Text>
          <Group gap={6}>
            {[
              'ok',
              'channel',
              ...(kind ? KINDS[kind].fields : ['message_id']),
              ...(kind && kind !== 'telegram' ? ['duplicate'] : []),
              'error',
            ].map((f) => (
              <Code key={f}>{`${target}.${f}`}</Code>
            ))}
          </Group>
        </Stack>
      </Paper>

      <Alert variant="light" color="blue" icon={<IconInfoCircle size="1rem" />}>
        A preview never sends: it passes the record on with <Code>{`${target}.preview`}</Code> set, so testing the
        workflow cannot message a real customer.
      </Alert>
    </Stack>
  );
}
