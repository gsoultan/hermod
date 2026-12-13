import { Badge, Code, Collapse, Group, Paper, Stack, Switch, Text, TextInput, ThemeIcon } from '@mantine/core';
import { IconArrowRight, IconCircleCheck, IconCircleX } from '@tabler/icons-react';
import type { FC } from 'react';

export type SequentialSectionProps = {
  /** The sink node being edited. */
  nodeId: string;
  /** Its config, as the editor's store holds it. */
  data: Record<string, any>;
  /** The saved connection the node writes to: its type and config. */
  sink?: { type?: string; config?: Record<string, any> } | null;
  updateNodeConfig: (nodeId: string, config: Record<string, any>) => void;
};

/** What a sink that sends a message can hand on, by channel. */
const ANSWER_FIELDS: Record<string, string[]> = {
  email: ['message_id', 'status'],
  push: ['message_id', 'deliveries'],
  whatsapp: ['message_id', 'status', 'deliveries'],
  telegram: ['message_id', 'deliveries'],
  telegram_bot: ['message_id', 'chat_id', 'date'],
};

/** The answer fields this sink can pass on, or none for a sink that only stores. */
export function answerFields(data: { type?: string; config?: Record<string, any> }): string[] {
  if (data.type === 'telegram') return ANSWER_FIELDS.telegram_bot;
  if (data.type !== 'panmail') return [];
  const channel = String(data.config?.channel || 'email').toLowerCase();
  return ANSWER_FIELDS[channel] ?? ANSWER_FIELDS.email;
}

/**
 * "Continue after this write" on a sink node.
 *
 * Off, a sink is the end of its branch and the engine's writers deliver the
 * record in the background. On, the node writes the record itself and passes
 * it on through two outputs: Written, once the write has landed, and Failed.
 * Any steps can follow, including more transforms and another sink. A sink
 * that sends a message (panmail, Telegram) can also add what the provider
 * answered to the record, for the steps after it.
 */
export const SequentialSection: FC<SequentialSectionProps> = ({ nodeId, data, sink, updateNodeConfig }) => {
  // A node with no decision of its own follows the connection's Sequential
  // Execution, as the engine does (resolveSinkNodeSequential).
  const on = typeof data.sequential === 'boolean' ? data.sequential : String(sink?.config?.sequential ?? '') === 'true';
  const fields = answerFields(sink ?? data);
  const target = String(data.answerField ?? '').trim();

  return (
    <Paper data-testid="sink-sequential">
      <Stack gap="sm">
        <Switch
          label="Continue after this write"
          description="Write the record here, then pass it on to the next steps: transforms, another sink, anything. They run only once this write has landed."
          checked={on}
          onChange={(e) => updateNodeConfig(nodeId, { sequential: e.currentTarget.checked })}
        />
        <Collapse expanded={on}>
          <Stack gap="sm" pt={4}>
            <Stack gap={6} aria-label="Where the record goes next">
              <Group gap="xs" wrap="nowrap">
                <ThemeIcon size="sm" radius="xl" variant="light" color="green">
                  <IconCircleCheck size="0.85rem" />
                </ThemeIcon>
                <Text size="sm" fw={500} w={64}>
                  Written
                </Text>
                <IconArrowRight size="0.85rem" color="var(--mantine-color-dimmed)" />
                <Text size="xs" c="dimmed">
                  The record carries on down the green output.
                </Text>
              </Group>
              <Group gap="xs" wrap="nowrap">
                <ThemeIcon size="sm" radius="xl" variant="light" color="red">
                  <IconCircleX size="0.85rem" />
                </ThemeIcon>
                <Text size="sm" fw={500} w={64}>
                  Failed
                </Text>
                <IconArrowRight size="0.85rem" color="var(--mantine-color-dimmed)" />
                <Text size="xs" c="dimmed">
                  Goes down the red output, such as to an error table. Left unconnected, the record is retried and
                  dead-lettered as usual.
                </Text>
              </Group>
            </Stack>

            {fields.length > 0 && (
              <>
                <TextInput
                  label="Pass on the answer as"
                  placeholder="sent"
                  value={data.answerField ?? ''}
                  onChange={(e) => updateNodeConfig(nodeId, { answerField: e.currentTarget.value })}
                  description="Adds what the provider answered to the record under this field. Blank passes the record on unchanged."
                />
                {target && (
                  <Group gap={6} aria-label="Fields the next steps can read">
                    <Text size="xs" c="dimmed">
                      The next steps can read
                    </Text>
                    {fields.map((f) => (
                      <Badge key={f} variant="light" color="gray" radius="sm" style={{ textTransform: 'none' }}>
                        <Code bg="transparent" fz="xs">{`${target}.${f}`}</Code>
                      </Badge>
                    ))}
                  </Group>
                )}
              </>
            )}
          </Stack>
        </Collapse>
      </Stack>
    </Paper>
  );
};
