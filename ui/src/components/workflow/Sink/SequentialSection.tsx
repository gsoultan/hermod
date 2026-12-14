import {
  Alert,
  Badge,
  Button,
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
import { IconCircleCheck, IconCircleX, IconPlayerPlay } from "@tabler/icons-react";
import { useState, type FC, type ReactNode } from "react";
import { useShallow } from "zustand/react/shallow";
import { useWorkflowStore } from "@/pages/workflows/WorkflowEditor/store/useWorkflowStore";
import {
  FAILURE_ANSWER_FIELDS,
  answerFieldName,
  defaultAnswerField,
  previewsByWrite,
  writtenFields,
} from "./sinkAnswer";

export type SequentialSectionProps = {
  /** The sink node being edited. */
  nodeId: string;
  /** Its config, as the editor's store holds it. */
  data: Record<string, any>;
  /** The saved connection the node writes to: its type and config. */
  sink?: { type?: string; config?: Record<string, any> } | null;
  updateNodeConfig: (nodeId: string, config: Record<string, any>) => void;
  /** Runs the workflow's preview on its samples; the answer below updates. */
  onRunPreview?: () => void;
  /** Whether that preview is running. */
  isPreviewing?: boolean;
};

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
  onRunPreview,
  isPreviewing = false,
}) => {
  const { edges, setEdges, testResults } = useWorkflowStore(
    useShallow((st) => ({
      edges: st.edges,
      setEdges: st.setEdges,
      testResults: st.testResults,
    })),
  );
  const [confirmOff, setConfirmOff] = useState(false);

  // A node with no decision of its own follows the connection's Sequential
  // Execution, as the engine does (resolveSinkNodeSequential).
  const on =
    typeof data.sequential === "boolean"
      ? data.sequential
      : String(sink?.config?.sequential ?? "") === "true";
  const target = answerFieldName(data, sink);
  const fields = writtenFields(sink);
  const outgoing = edges.filter((e) => e.source === nodeId);

  // What this node passed on in the last Test, under its answer field.
  const lastStep = (testResults ?? []).find((r: any) => r?.node_id === nodeId);
  const lastAnswer = lastStep?.payload?.[target];

  const turnOff = (removeConnections: boolean) => {
    if (removeConnections) {
      setEdges((eds) => eds.filter((e) => e.source !== nodeId));
    }
    updateNodeConfig(nodeId, { sequential: false });
    setConfirmOff(false);
  };

  return (
    <Stack gap="lg" data-testid="sink-sequential">
      <Paper withBorder radius="md" p="md">
        <Switch
          size="md"
          label="Continue after this write"
          description="Write the record here, then hand it to the next steps: transforms, another sink, anything. They run only once this write has finished."
          checked={on}
          onChange={(e) => {
            if (e.currentTarget.checked) {
              setConfirmOff(false);
              updateNodeConfig(nodeId, { sequential: true });
            } else if (outgoing.length > 0) {
              setConfirmOff(true);
            } else {
              turnOff(false);
            }
          }}
          styles={{ label: { fontWeight: 600 }, description: { marginTop: 4 } }}
        />
        {confirmOff && (
          <Alert
            mt="md"
            color="orange"
            variant="light"
            title="Remove the steps' connections?"
            data-testid="sink-sequential-confirm-off"
          >
            <Stack gap="sm">
              <Text size="sm">
                {outgoing.length === 1
                  ? "One connection leaves this sink."
                  : `${outgoing.length} connections leave this sink.`}{" "}
                Without Continue, a sink is the end of its branch, so turning it
                off removes them.
              </Text>
              <Group gap="sm">
                <Button size="xs" color="orange" onClick={() => turnOff(true)}>
                  Remove and turn off
                </Button>
                <Button
                  size="xs"
                  variant="default"
                  onClick={() => setConfirmOff(false)}
                >
                  Keep it on
                </Button>
              </Group>
            </Stack>
          </Alert>
        )}
      </Paper>

      <Collapse expanded={on}>
        <Stack gap="lg">
          <Stack gap="xs">
            <SectionLabel>Outputs</SectionLabel>
            <SimpleGrid
              type="container"
              cols={{ base: 1, "520px": 2 }}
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
                text={`Every retry failed or the destination refused. The record carries on down the red output with ${FAILURE_ANSWER_FIELDS.map((f) => `${target}.${f}`).join(", ")}.`}
                note="Left unconnected, the record goes to the dead-letter queue as it does today."
              />
            </SimpleGrid>
          </Stack>

          <Stack gap="xs">
            <Divider />
            <SectionLabel pt="xs">Answer</SectionLabel>
            <Group align="flex-start" gap="xl" wrap="wrap">
              <TextInput
                w={260}
                label="Pass on the answer as"
                placeholder={defaultAnswerField(sink)}
                value={data.answerField ?? ""}
                onChange={(e) =>
                  updateNodeConfig(nodeId, {
                    answerField: e.currentTarget.value,
                  })
                }
                description={`Blank uses "${defaultAnswerField(sink)}".`}
              />
              <Stack
                gap={6}
                style={{ flex: 1, minWidth: 240 }}
                aria-label="Fields the next steps can read"
              >
                <Text size="sm" fw={500}>
                  Fields the next steps can read
                </Text>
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
                      <Code bg="transparent" fz="xs" c="inherit">
                        {`${target}.${f}`}
                      </Code>
                    </Badge>
                  ))}
                </Group>
                {(sink?.type === "postgres" || sink?.type === "yugabyte") && (
                  <Text size="xs" c="dimmed">
                    Plus any column the database fills in, such as a generated
                    id or a default.
                  </Text>
                )}
              </Stack>
            </Group>
          </Stack>

          <Stack gap="xs" data-testid="sink-sequential-last-answer">
            <Group justify="space-between" align="center" wrap="nowrap">
              <SectionLabel>Answer in the last preview</SectionLabel>
              {onRunPreview && (
                <Button
                  size="xs"
                  variant="light"
                  leftSection={<IconPlayerPlay size="0.9rem" />}
                  loading={isPreviewing}
                  onClick={onRunPreview}
                >
                  Run preview
                </Button>
              )}
            </Group>
            {lastAnswer !== undefined && (
              <Code block fz="xs">
                {JSON.stringify(lastAnswer, null, 2)}
              </Code>
            )}
            <Text size="xs" c="dimmed">
              {lastAnswer === undefined &&
                (onRunPreview
                  ? "Run preview to see what this write passes on. "
                  : "Run Test to see what this write passes on. ")}
              {previewsByWrite(sink)
                ? "The write runs and is rolled back, so nothing is kept."
                : "Nothing is sent: the values are labelled samples."}{" "}
              Turn on Test as failed to see the Failed output.
            </Text>
          </Stack>
        </Stack>
      </Collapse>
    </Stack>
  );
};

/** A small uppercase heading inside the section. */
const SectionLabel: FC<{ children: ReactNode; pt?: string }> = ({
  children,
  pt,
}) => (
  <Text
    size="xs"
    fw={700}
    c="dimmed"
    tt="uppercase"
    pt={pt}
    style={{ letterSpacing: "0.04em" }}
  >
    {children}
  </Text>
);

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
