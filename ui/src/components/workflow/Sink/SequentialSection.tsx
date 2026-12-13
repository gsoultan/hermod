import {
  Badge,
  Code,
  Collapse,
  Divider,
  Group,
  Paper,
  SimpleGrid,
  Stack,
  Switch,
  Text,
  TextInput,
  ThemeIcon,
} from "@mantine/core";
import { IconCircleCheck, IconCircleX } from "@tabler/icons-react";
import type { FC, ReactNode } from "react";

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
  email: ["message_id", "status"],
  push: ["message_id", "deliveries"],
  whatsapp: ["message_id", "status", "deliveries"],
  telegram: ["message_id", "deliveries"],
  telegram_bot: ["message_id", "chat_id", "date"],
};

/** The answer fields this sink can pass on, or none for a sink that only stores. */
export function answerFields(data: {
  type?: string;
  config?: Record<string, any>;
}): string[] {
  if (data.type === "telegram") return ANSWER_FIELDS.telegram_bot;
  if (data.type !== "panmail") return [];
  const channel = String(data.config?.channel || "email").toLowerCase();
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
export const SequentialSection: FC<SequentialSectionProps> = ({
  nodeId,
  data,
  sink,
  updateNodeConfig,
}) => {
  // A node with no decision of its own follows the connection's Sequential
  // Execution, as the engine does (resolveSinkNodeSequential).
  const on =
    typeof data.sequential === "boolean"
      ? data.sequential
      : String(sink?.config?.sequential ?? "") === "true";
  const fields = answerFields(sink ?? data);
  const target = String(data.answerField ?? "").trim();

  return (
    <Stack gap="lg" data-testid="sink-sequential">
      <Paper withBorder radius="md" p="md">
        <Switch
          size="md"
          label="Continue after this write"
          description="Write the record here, then hand it to the next steps: transforms, another sink, anything. They run only once this write has finished."
          checked={on}
          onChange={(e) =>
            updateNodeConfig(nodeId, { sequential: e.currentTarget.checked })
          }
          styles={{ label: { fontWeight: 600 }, description: { marginTop: 4 } }}
        />
      </Paper>

      <Collapse expanded={on}>
        <Stack gap="lg">
          <Stack gap="xs">
            <Text
              size="xs"
              fw={700}
              c="dimmed"
              tt="uppercase"
              style={{ letterSpacing: "0.04em" }}
            >
              Outputs
            </Text>
            <SimpleGrid
              cols={{ base: 1, sm: 2 }}
              spacing="md"
              aria-label="Where the record goes next"
            >
              <OutputCard
                color="green"
                icon={<IconCircleCheck size="1.1rem" />}
                title="Written"
                text="The write finished. The record, with the answer below, carries on down the green output."
              />
              <OutputCard
                color="red"
                icon={<IconCircleX size="1.1rem" />}
                title="Failed"
                text="Every retry failed or the provider refused. The record and its error go down the red output."
                note="Left unconnected, the record goes to the dead-letter queue as it does today."
              />
            </SimpleGrid>
          </Stack>

          {fields.length > 0 && (
            <Stack gap="xs">
              <Divider />
              <Text
                size="xs"
                fw={700}
                c="dimmed"
                tt="uppercase"
                pt="xs"
                style={{ letterSpacing: "0.04em" }}
              >
                Provider answer
              </Text>
              <Group align="flex-start" gap="xl" wrap="wrap">
                <TextInput
                  w={260}
                  label="Pass on the answer as"
                  placeholder="sent"
                  value={data.answerField ?? ""}
                  onChange={(e) =>
                    updateNodeConfig(nodeId, {
                      answerField: e.currentTarget.value,
                    })
                  }
                  description="Blank passes the record on unchanged."
                />
                <Stack
                  gap={6}
                  style={{ flex: 1, minWidth: 240 }}
                  aria-label="Fields the next steps can read"
                >
                  <Text size="sm" fw={500}>
                    Fields the next steps can read
                  </Text>
                  {target ? (
                    <Group gap={6}>
                      {fields.map((f) => (
                        <Badge
                          key={f}
                          variant="light"
                          color="indigo"
                          radius="sm"
                          size="lg"
                          style={{ textTransform: "none", fontWeight: 500 }}
                        >
                          <Code
                            bg="transparent"
                            fz="xs"
                            c="inherit"
                          >{`${target}.${f}`}</Code>
                        </Badge>
                      ))}
                    </Group>
                  ) : (
                    <Text size="xs" c="dimmed">
                      Name the field to see what the next steps receive.
                    </Text>
                  )}
                </Stack>
              </Group>
            </Stack>
          )}
        </Stack>
      </Collapse>
    </Stack>
  );
};

type OutputCardProps = {
  color: "green" | "red";
  icon: ReactNode;
  title: string;
  text: string;
  note?: string;
};

/** One of the sink's two outputs, as the canvas draws it. */
const OutputCard: FC<OutputCardProps> = ({
  color,
  icon,
  title,
  text,
  note,
}) => (
  <Paper
    withBorder
    radius="md"
    p="md"
    style={{ borderLeft: `3px solid var(--mantine-color-${color}-6)` }}
  >
    <Stack gap={6}>
      <Group gap="xs">
        <ThemeIcon size="md" radius="xl" variant="light" color={color}>
          {icon}
        </ThemeIcon>
        <Text fw={600} size="sm">
          {title}
        </Text>
      </Group>
      <Text size="sm" c="dimmed" lh={1.5}>
        {text}
      </Text>
      {note && (
        <Text size="xs" c="dimmed" lh={1.5}>
          {note}
        </Text>
      )}
    </Stack>
  </Paper>
);
