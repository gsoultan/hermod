import { Fragment } from 'react'
import {
  Alert, Anchor, Badge, Box, Checkbox, Group, NumberInput, Paper, Radio, Stack, TagsInput, Text, ThemeIcon,
  useMantineColorScheme,
} from '@mantine/core'
import { IconAlertTriangle, IconArrowRight, IconInfoCircle, IconShieldLock } from '@tabler/icons-react'
import { Link } from '@tanstack/react-router'
import { useShallow } from 'zustand/react/shallow'
import { DurationInput } from '@/components/shared/DurationInput'
import { useWorkflowStore, type OnFailure } from '../store/useWorkflowStore'
import {
  FAILURE_CHOICES, failureSummary, failureTimeline, heldWhilePaused, isChangeStream, reconnectWaits, sinkRetryOverride,
} from '../utils/failureHandling'

interface FailureHandlingPanelProps {
  sources: any[]
  sinks: any[]
}

/**
 * "When a message fails": how often a message is tried, how long to wait
 * between tries, and what happens after the last one. It replaces the
 * Reliability Policy and Retry & Reconnect boxes. The workflow's own
 * reconnect wait is gone: the engine never read it, and each source has its
 * own, shown here with a link to change it.
 */
export function FailureHandlingPanel({ sources, sinks }: FailureHandlingPanelProps) {
  const { colorScheme } = useMantineColorScheme()
  const isDark = colorScheme === 'dark'
  const s = useWorkflowStore(useShallow((st) => ({
    nodes: st.nodes,
    onFailure: st.onFailure,
    maxRetries: st.maxRetries,
    retryInterval: st.retryInterval,
    deadLetterKeyFields: st.deadLetterKeyFields,
    dlqThreshold: st.dlqThreshold,
    prioritizeDLQ: st.prioritizeDLQ,
    setOnFailure: st.setOnFailure,
    setMaxRetries: st.setMaxRetries,
    setRetryInterval: st.setRetryInterval,
    setDeadLetterKeyFields: st.setDeadLetterKeyFields,
    setDlqThreshold: st.setDlqThreshold,
    setPrioritizeDLQ: st.setPrioritizeDLQ,
  })))

  const refIds = (type: string) => new Set(s.nodes.filter((n: any) => n.type === type).map((n: any) => n.data?.ref_id ?? n.data?.refId))
  const usedSources = sources.filter((src) => refIds('source').has(src.id))
  const usedSinks = sinks.filter((snk) => refIds('sink').has(snk.id))
  const overrides = usedSinks.map((snk) => ({ sink: snk, own: sinkRetryOverride(snk.config) })).filter((o) => o.own)
  const changeStream = usedSources.find(isChangeStream)
  const parks = s.onFailure !== 'leave_on_source'
  const tries = Math.max(1, s.maxRetries || 1)

  return (
    <Paper withBorder p="md" radius="md" bg={isDark ? 'dark.7' : 'blue.0'} data-testid="failure-panel">
      <Group gap="xs" mb="md">
        <ThemeIcon variant="light" color="blue" size="sm">
          <IconShieldLock size="0.8rem" />
        </ThemeIcon>
        <Text fw={700} size="sm">When a message fails</Text>
      </Group>

      <Stack gap="md">
        <NumberInput
          label="Tries per message"
          description="The first try counts. 1 means no retry."
          value={s.maxRetries}
          onChange={(v) => s.setMaxRetries(Math.max(1, Number(v) || 1))}
          min={1}
          max={100}
          size="xs"
          w={160}
        />
        <DurationInput
          label="Wait before trying again"
          description="Each retry waits this much longer than the one before."
          value={s.retryInterval}
          onChange={s.setRetryInterval}
          data-testid="retry-wait"
        />

        <Radio.Group
          label="After the last try"
          value={s.onFailure}
          onChange={(v) => s.setOnFailure(v as OnFailure)}
          size="xs"
        >
          <Stack gap={8} mt={6}>
            {FAILURE_CHOICES.map((c) => (
              <Radio
                key={c.value}
                value={c.value}
                label={(
                  <Group gap={6}>
                    <Text size="xs" fw={500}>{c.label}</Text>
                    {c.badge && <Badge size="xs" variant="light" color={c.badge.color}>{c.badge.text}</Badge>}
                  </Group>
                )}
              />
            ))}
          </Stack>
        </Radio.Group>

        <Box data-testid="failure-timeline">
          <Group gap={4} wrap="wrap">
            {failureTimeline(tries, s.retryInterval).map((step, i) => (
              <Fragment key={i}>
                {i > 0 && <IconArrowRight size={10} style={{ opacity: 0.5 }} />}
                <Badge size="xs" variant={step.kind === 'try' ? 'filled' : 'outline'} color={step.kind === 'try' ? 'blue' : 'gray'}>
                  {step.label}
                </Badge>
              </Fragment>
            ))}
            <IconArrowRight size={10} style={{ opacity: 0.5 }} />
            <Badge size="xs" variant="light" color={s.onFailure === 'pause' ? 'orange' : s.onFailure === 'dead_letter' ? 'grape' : 'gray'}>
              {FAILURE_CHOICES.find((c) => c.value === s.onFailure)?.label}
            </Badge>
          </Group>
          <Text size="xs" mt={6} data-testid="failure-summary">{failureSummary(s.onFailure, tries, s.retryInterval)}</Text>
        </Box>

        {s.onFailure === 'pause' && (
          <Alert variant="light" color="orange" icon={<IconAlertTriangle size={16} />} p="xs">
            <Text size="xs">
              While it is paused, {heldWhilePaused(changeStream ?? usedSources[0])}. You get an alert on your
              notification channels when it pauses, and the workflow page shows the message with Retry and Skip.
            </Text>
          </Alert>
        )}
        {s.onFailure !== 'pause' && changeStream && (
          <Alert variant="light" color="blue" icon={<IconInfoCircle size={16} />} p="xs" data-testid="cdc-hint">
            <Text size="xs">
              {changeStream.name} streams database changes. If a later change to the same row must not overtake one
              that failed, choose <b>Pause the workflow</b>.
            </Text>
          </Alert>
        )}

        {overrides.length > 0 && (
          <Stack gap={4}>
            <Text size="xs" fw={600}>Sinks with tries and waits of their own</Text>
            {overrides.map(({ sink, own }) => (
              <Group key={sink.id} gap={6}>
                <Text size="xs">{sink.name}: {own}</Text>
                <Anchor size="xs" component={Link} to="/sinks/$sinkId/edit" params={{ sinkId: sink.id } as any}>Change</Anchor>
              </Group>
            ))}
          </Stack>
        )}

        {usedSources.length > 0 && (
          <Stack gap={4}>
            <Text size="xs" fw={600}>If a connection drops</Text>
            {usedSources.map((src) => {
              const waits = reconnectWaits(src.config)
              return (
                <Group key={src.id} gap={6}>
                  <Text size="xs">
                    {src.name} reconnects after {waits.length ? waits.join(', then ') : 'the default wait'}
                    {waits.length > 1 ? ', then keeps the last wait' : ''}.
                  </Text>
                  <Anchor size="xs" component={Link} to="/sources/$sourceId/edit" params={{ sourceId: src.id } as any}>Change</Anchor>
                </Group>
              )
            })}
          </Stack>
        )}

        <Stack gap="sm" style={{ opacity: parks ? 1 : 0.5 }} data-testid="dead-letter-fields">
          <Text size="xs" fw={600}>Dead Letters</Text>
          {!parks && <Text size="xs" c="dimmed">Nothing is parked while failed messages stay on the source.</Text>}
          <TagsInput
            label="Record key fields"
            description="Payload fields, as dot paths, that say which record a message is. A record that fails again is then counted on its row even when the rest of the payload changes. Empty, the whole payload decides."
            placeholder="e.g. Application.application_id"
            value={s.deadLetterKeyFields}
            onChange={s.setDeadLetterKeyFields}
            disabled={!parks}
            size="xs"
            splitChars={[',', ' ']}
          />
          <NumberInput
            label="Alert when this many are waiting"
            placeholder="0 (off)"
            value={s.dlqThreshold}
            onChange={(val) => s.setDlqThreshold(Number(val))}
            min={0}
            size="xs"
            disabled={!parks}
          />
          <Checkbox
            label={<Text size="xs" fw={500}>Replay dead letters on startup</Text>}
            description="Each time the workflow starts, replay what it has waiting on the Dead Letters page, oldest first."
            checked={s.prioritizeDLQ}
            onChange={(e) => s.setPrioritizeDLQ(e.currentTarget.checked)}
            disabled={!parks}
          />
        </Stack>
      </Stack>
    </Paper>
  )
}
