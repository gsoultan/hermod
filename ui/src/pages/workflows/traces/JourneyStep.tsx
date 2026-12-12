import { useState } from 'react';
import {
  Alert, Box, Code, Group, Paper, ScrollArea, SegmentedControl, SimpleGrid, Stack, Text,
} from '@mantine/core';
import { IconCircleX } from '@tabler/icons-react';
import { formatDateTime } from '@/utils/dateUtils';
import { formatDuration } from '@/lib/executions';
import { DiagnosisCard } from '@/components/diagnosis/DiagnosisCard';
import type { Diagnosis } from '@/lib/diagnosis';

export interface TraceStep {
  node_id: string;
  timestamp?: string;
  duration_ms?: number;
  duration?: number;
  error?: string;
  /** Why the step failed and what to do, laid out; absent when not diagnosed. */
  diagnosis?: Diagnosis;
  before?: unknown;
  after?: unknown;
  data?: unknown;
}

/** A payload, as tall as it is up to a cap, then scrolling inside itself. */
function Payload({ label, value }: { label: string; value: unknown }) {
  return (
    <Box miw={0}>
      {label && <Text fz={12.5} mb={4} c="dimmed">{label}</Text>}
      <Paper withBorder radius={8} p="xs" className="hermod-payload">
        <ScrollArea.Autosize mah={220} type="auto">
          <Code block bg="transparent" p={0} style={{ whiteSpace: 'pre' }}>{JSON.stringify(value ?? {}, null, 2)}</Code>
        </ScrollArea.Autosize>
      </Paper>
    </Box>
  );
}

/**
 * One node a message passed through, on the journey's timeline.
 *
 * `compact` is the phone layout: a narrower gutter and card, and the input and
 * output behind a switch rather than stacked, so a step is one screen's worth
 * of scrolling instead of three.
 */
export function JourneyStep({ step, nodeName, compact, editorHref }: {
  step: TraceStep; nodeName?: string; compact: boolean;
  /** The flow's editor, where the step's settings are. */
  editorHref?: string;
}) {
  const [side, setSide] = useState<'before' | 'after'>('after');
  const duration = step.duration_ms || Math.round((step.duration ?? 0) / 1000000);
  const hasPair = step.before !== undefined || step.after !== undefined;
  const after = step.after ?? step.data;

  return (
    <Box className="hermod-journey-step" data-compact={compact || undefined} data-failed={step.error ? true : undefined}>
      <Box component="i" className="hermod-journey-dot" aria-hidden />
      <Paper withBorder radius={10} p={compact ? 'sm' : 'md'}>
        <Stack gap="xs">
          <Group justify="space-between" align="flex-start" wrap="nowrap" gap="xs">
            <Box miw={0}>
              <Text className="hermod-name" truncate>{nodeName || step.node_id}</Text>
              <Text fz={12.5} c="dimmed" truncate>
                {formatDateTime(step.timestamp)}
                {nodeName && <> · <span className="hermod-mono" title="Internal step id">{step.node_id}</span></>}
              </Text>
            </Box>
            <Text fz={12.5} c="dimmed" className="hermod-num" style={{ flex: 'none', whiteSpace: 'nowrap' }}>{formatDuration(duration)}</Text>
          </Group>

          {step.error && step.diagnosis && <DiagnosisCard diagnosis={step.diagnosis} error={step.error} editorHref={editorHref} />}
          {step.error && !step.diagnosis && (
            <Alert color="red" variant="light" icon={<IconCircleX size="1rem" />} title="This step failed" p={compact ? 'xs' : undefined}>
              <Text size="sm" style={{ overflowWrap: 'anywhere' }}>{step.error}</Text>
            </Alert>
          )}

          {hasPair ? (
            compact ? (
              <Stack gap={6}>
                <SegmentedControl
                  size="xs"
                  fullWidth
                  value={side}
                  onChange={(v) => setSide(v as 'before' | 'after')}
                  data={[{ value: 'before', label: 'Input' }, { value: 'after', label: 'Output' }]}
                  aria-label="Show the step's input or output"
                />
                <Payload label="" value={side === 'before' ? step.before : after} />
              </Stack>
            ) : (
              <SimpleGrid cols={{ base: 1, md: 2 }} spacing="md">
                <Payload label="Input" value={step.before} />
                <Payload label="Output" value={after} />
              </SimpleGrid>
            )
          ) : step.data !== undefined && (
            <Payload label="Data" value={step.data} />
          )}
        </Stack>
      </Paper>
    </Box>
  );
}
