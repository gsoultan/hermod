import { Alert, Box, Group, Paper, Progress, Stack, Table, Text } from '@mantine/core';
import { IconAlertTriangle } from '@tabler/icons-react';
import { StatePill, type Tone } from '@/components/rows';
import { TableCard } from '@/components/table/TableCard';

/** The engine's status frame from /api/ws/status. Durations are nanoseconds. */
export interface EngineStatus {
  workflow_id?: string;
  engine_status?: string;
  processed_count?: number;
  dead_letter_count?: number;
  throughput?: number;
  error_rate?: number;
  backpressure?: number;
  avg_latency?: number;
  lag?: number;
  sink_buffer_fill?: Record<string, number>;
  sink_cb_statuses?: Record<string, string>;
  sink_statuses?: Record<string, string>;
  node_metrics?: Record<string, number>;
  node_error_metrics?: Record<string, number>;
  node_latencies?: Record<string, number>;
}

interface TuningMetricsProps {
  /** Whether the flow is switched on. An off flow has no engine and so no readings. */
  active: boolean;
  status: EngineStatus | null;
  nodeNames: Map<string, string>;
  connectionNames: Record<string, string>;
}

const HIGH_ERROR_RATE = 0.05;
const HIGH_BACKPRESSURE = 0.8;
const MAX_STEPS = 10;

const count = new Intl.NumberFormat();

function formatDuration(ns: number | undefined): string {
  if (!ns || ns <= 0) return '—';
  const ms = ns / 1_000_000;
  if (ms < 1) return `${Math.round(ns / 1000)} µs`;
  if (ms < 1000) return `${Math.round(ms)} ms`;
  return `${(ms / 1000).toFixed(1)} s`;
}

const percent = (v: number, digits = 0) => `${(v * 100).toFixed(digits)}%`;

function Metric({ label, value, unit, note, alert }: { label: string; value: string; unit?: string; note?: string; alert?: boolean }) {
  return (
    <div className="hermod-stat" data-metric={label}>
      <Text className="hermod-stat-label">{label}</Text>
      <Text className="hermod-stat-value hermod-num" data-alert={alert || undefined}>
        {value}
        {unit && <small> {unit}</small>}
      </Text>
      {note && <Text className="hermod-stat-note" truncate="end">{note}</Text>}
    </div>
  );
}

function breakerTone(state: string | undefined): Tone {
  if (state === 'open') return 'err';
  if (state === 'half-open') return 'warn';
  return 'ok';
}

const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1).replace(/-/g, ' ');

/**
 * The live half of the Tuning tab: what the running engine reports, read from
 * its status frame. Every figure here comes from the frame; none is invented.
 */
export function TuningMetrics({ active, status, nodeNames, connectionNames }: TuningMetricsProps) {
  if (!active) {
    return <Text c="dimmed" size="sm">This flow is off. Turn the flow on to see live metrics.</Text>;
  }
  if (!status) {
    return <Text c="dimmed" size="sm">Waiting for the first reading from the engine…</Text>;
  }

  const errorRate = status.error_rate ?? 0;
  const backpressure = status.backpressure ?? 0;
  const throughput = status.throughput ?? 0;

  const sinkIds = Array.from(new Set([
    ...Object.keys(status.sink_buffer_fill ?? {}),
    ...Object.keys(status.sink_cb_statuses ?? {}),
  ]));

  const nodeIds = Array.from(new Set([
    ...Object.keys(status.node_metrics ?? {}),
    ...Object.keys(status.node_latencies ?? {}),
    ...Object.keys(status.node_error_metrics ?? {}),
  ]));
  const steps = nodeIds
    .map((id) => ({
      id,
      name: nodeNames.get(id) ?? id,
      runs: status.node_metrics?.[id] ?? 0,
      errors: status.node_error_metrics?.[id] ?? 0,
      latency: status.node_latencies?.[id] ?? 0,
    }))
    // Slowest first, then the busiest: the step worth tuning is at the top.
    .sort((a, b) => b.latency - a.latency || b.errors - a.errors || b.runs - a.runs)
    .slice(0, MAX_STEPS);

  const healthy = errorRate <= HIGH_ERROR_RATE && backpressure <= HIGH_BACKPRESSURE;

  return (
    <Stack gap="lg">
      <Paper withBorder radius={10} style={{ overflow: 'hidden' }}>
        <Box className="hermod-stats hermod-stats-6" role="group" aria-label="Live readings">
          <Metric label="Throughput" value={throughput.toFixed(1)} unit="msg/s" />
          <Metric label="Error rate" value={percent(errorRate, 2)} alert={errorRate > HIGH_ERROR_RATE} />
          <Metric label="Backpressure" value={percent(backpressure)} alert={backpressure > HIGH_BACKPRESSURE} />
          <Metric label="Average latency" value={formatDuration(status.avg_latency)} />
          <Metric label="Processed" value={count.format(status.processed_count ?? 0)} />
          <Metric label="Dead-lettered" value={count.format(status.dead_letter_count ?? 0)} alert={(status.dead_letter_count ?? 0) > 0} />
        </Box>
      </Paper>

      <Stack gap="xs">
        {backpressure > HIGH_BACKPRESSURE && (
          <Alert icon={<IconAlertTriangle size={16} />} title="Sink buffers are filling up" color="orange">
            A sink is taking messages slower than they arrive. If it stays this way, Recommendations below says what to change.
          </Alert>
        )}
        {errorRate > HIGH_ERROR_RATE && (
          <Alert icon={<IconAlertTriangle size={16} />} title={`${percent(errorRate, 1)} of messages are failing`} color="red">
            The steps below show where. Suggested fixes appear below once a failure repeats.
          </Alert>
        )}
        {healthy && (
          <StatePill tone="ok" quiet>{throughput > 0 ? 'Running within normal limits.' : 'Running within normal limits. No messages in the last second.'}</StatePill>
        )}
      </Stack>

      {sinkIds.length > 0 && (
        <TableCard
          label="Sinks"
          minWidth={0}
          head={(
            <Table.Tr>
              <Table.Th>Sink</Table.Th>
              <Table.Th w="38%">Buffer</Table.Th>
              <Table.Th w={110}>Breaker</Table.Th>
            </Table.Tr>
          )}
        >
          {sinkIds.map((id) => {
            const fill = status.sink_buffer_fill?.[id] ?? 0;
            const breaker = status.sink_cb_statuses?.[id] || 'closed';
            return (
              <Table.Tr key={id}>
                <Table.Td><Text className="hermod-name hermod-name-wrap" title={connectionNames[id] ?? id}>{connectionNames[id] ?? id}</Text></Table.Td>
                <Table.Td>
                  <Group gap="xs" wrap="nowrap">
                    <Progress size="sm" value={fill * 100} color={fill > HIGH_BACKPRESSURE ? 'orange' : undefined} style={{ flex: 1 }} aria-hidden />
                    <Text className="hermod-num" fz={12.5} w={36} ta="right">{percent(fill)}</Text>
                  </Group>
                </Table.Td>
                <Table.Td><StatePill tone={breakerTone(breaker)} quiet>{sentence(breaker)}</StatePill></Table.Td>
              </Table.Tr>
            );
          })}
        </TableCard>
      )}

      {steps.length > 0 && (
        <TableCard
          label="Steps"
          minWidth={0}
          phoneFit
          head={(
            <Table.Tr>
              <Table.Th>Step</Table.Th>
              <Table.Th className="hermod-num hermod-fit-col" w={84}>Average</Table.Th>
              <Table.Th className="hermod-num hermod-wide-col" w={72}>Runs</Table.Th>
              <Table.Th className="hermod-num hermod-fit-col" w={84}>Failures</Table.Th>
            </Table.Tr>
          )}
        >
          {steps.map((s) => (
            <Table.Tr key={s.id}>
              <Table.Td><Text className="hermod-name hermod-name-wrap" title={s.name}>{s.name}</Text></Table.Td>
              <Table.Td className="hermod-num hermod-fit-col" style={{ whiteSpace: 'nowrap' }}>{formatDuration(s.latency)}</Table.Td>
              <Table.Td className="hermod-num hermod-wide-col">{count.format(s.runs)}</Table.Td>
              <Table.Td className="hermod-num hermod-fit-col" c={s.errors > 0 ? 'red' : undefined}>{count.format(s.errors)}</Table.Td>
            </Table.Tr>
          ))}
        </TableCard>
      )}
    </Stack>
  );
}
