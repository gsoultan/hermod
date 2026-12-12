import { Box, Paper, Text } from '@mantine/core';
import { useQuery } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { apiFetch } from '@/api';
import type { DashboardSample, DashboardStats } from '@/hooks/useDashboardStream';
import { Sparkline } from '@/components/table/Sparkline';
import { downsample, versusAverage, worstLag } from './homeModel';
import { NO_READING, latencyParts } from '@/utils/metricFormat';
import type { Workflow } from '@/types';

/** Points on each sparkline: an hour of five-second samples, a minute or two each. */
const SPARK_POINTS = 30;

const n = (v: number, digits = 0) => v.toLocaleString('en-US', { maximumFractionDigits: digits });

/** The last hour of the platform's samples, for the four trends. */
function useHour(vhost: string) {
  return useQuery({
    queryKey: ['dashboard', 'hour', vhost],
    queryFn: async () => {
      const res = await apiFetch(`/api/dashboard/history?vhost=${encodeURIComponent(vhost)}&window=1h`, { silent: true });
      if (!res.ok) return [];
      const data = (await res.json()) as DashboardSample[];
      return Array.isArray(data) ? data : [];
    },
    refetchInterval: 60_000,
  });
}

interface StatProps {
  label: string;
  value: ReactNode;
  unit?: string;
  note?: ReactNode;
  tone?: 'up' | 'warn' | 'flat' | 'down';
  points: number[];
  color: string;
}

function Stat({ label, value, unit, note, tone = 'flat', points, color }: StatProps) {
  return (
    <div className="hermod-stat">
      <Text className="hermod-stat-label">{label}</Text>
      <Text className="hermod-stat-value hermod-num">
        {value}
        {unit && <small>{unit}</small>}
      </Text>
      <Text className="hermod-stat-note" data-tone={tone} truncate="end">{note ?? ' '}</Text>
      <Sparkline points={downsample(points, SPARK_POINTS)} color={color} />
    </div>
  );
}

interface AtAGlanceProps {
  vhost: string;
  stats: DashboardStats;
  /** Messages a second now: the live chart's last point. */
  mps: number;
  workflows: Workflow[];
  deadLetters?: { queued?: number; last_24h?: number };
}

/**
 * The strip under Home's greeting: throughput, latency, consumer lag and dead
 * letters, each with its last hour as a sparkline. Latency is the average the
 * engine reports; it has no percentile to show.
 */
export function AtAGlance({ vhost, stats, mps, workflows, deadLetters }: AtAGlanceProps) {
  const { data: hour = [] } = useHour(vhost);
  const throughput = hour.map((s) => s.throughput ?? 0);
  const latency = hour.map((s) => s.avg_latency_ms ?? 0);
  const lag = hour.map((s) => s.total_lag ?? 0);
  const errors = hour.map((s) => s.total_errors ?? 0);
  const trend = versusAverage(mps, throughput);
  const behind = worstLag(workflows);
  const queued = deadLetters?.queued ?? 0;
  const avgLatency = latencyParts(stats.avg_latency_ms);

  return (
    <Paper withBorder radius={10} style={{ overflow: 'hidden' }}>
      <Box className="hermod-stats" role="group" aria-label="At a glance">
        <Stat
          label="Throughput"
          value={n(mps, mps < 10 ? 1 : 0)}
          unit="/s"
          note={trend?.text}
          tone={trend?.tone}
          points={throughput}
          color="var(--mantine-primary-color-filled)"
        />
        <Stat
          label="Average latency"
          value={avgLatency?.value ?? NO_READING}
          unit={avgLatency?.unit}
          note="per message"
          points={latency}
          color="var(--mantine-primary-color-filled)"
        />
        <Stat
          label="Consumer lag"
          value={n(stats.total_lag)}
          unit="waiting"
          note={behind ? behind.name : 'nothing behind'}
          tone={behind ? 'warn' : 'flat'}
          points={lag}
          color={behind ? 'var(--mantine-color-orange-6)' : 'var(--mantine-primary-color-filled)'}
        />
        <Stat
          label="Dead letters, 24 h"
          value={n(deadLetters?.last_24h ?? 0)}
          note={queued > 0 ? `${n(queued)} waiting to retry` : 'none waiting'}
          tone={queued > 0 ? 'warn' : 'flat'}
          points={errors}
          color="var(--mantine-color-dimmed)"
        />
      </Box>
    </Paper>
  );
}
