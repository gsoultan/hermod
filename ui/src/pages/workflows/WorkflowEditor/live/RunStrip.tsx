import { useEffect, useMemo } from 'react';
import { Button, Group, SegmentedControl, Switch, Text, Tooltip } from '@mantine/core';
import { IconPlayerPlay, IconPlayerStop } from '@tabler/icons-react';
import { useShallow } from 'zustand/react/shallow';
import { useWorkflowStore } from '../store/useWorkflowStore';
import { useNow } from '../nodes/stepRun';
import {
  formatRunMs,
  isRunOver,
  replayMoment,
  runAt,
  runCounts,
  runTakingLong,
  skippedTick,
  type RunCounts,
  type RunProgress,
} from './runProgress';
import { describeSchedule, type FlowSchedule } from '@/lib/flowSchedule';

const clock = (ms: number) => new Date(ms).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
const clockShort = (ms: number) => new Date(ms).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });

/** "3m 12s" until a moment. */
function countdown(ms: number): string {
  const s = Math.max(0, Math.ceil(ms / 1000));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${String(s % 60).padStart(2, '0')}s`;
  const h = Math.floor(m / 60);
  return `${h}h ${m % 60}m`;
}

/** Elapsed time as a clock: 0:08, 5:20. */
const elapsed = (ms: number) => {
  const s = Math.max(0, Math.floor(ms / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
};

/** The replay speeds offered, relative to a pace that plays any run in about eight seconds. */
const REPLAY_TARGET_MS = 8000;
const SPEEDS = ['0.5', '1', '2'] as const;

export function replaySpeed(run: RunProgress, factor: number): number {
  const took = Math.max(1, (run.finished_at ?? run.started_at) - run.started_at);
  return (took / REPLAY_TARGET_MS) * factor;
}

/** The run's steps as one bar: done, working, failed, skipped, waiting. */
export function RunBar({ counts, showCounts = true }: { counts: RunCounts; showCounts?: boolean }) {
  const total = Math.max(1, counts.done + counts.running + counts.failed + counts.skipped + counts.waiting);
  const pct = (n: number) => `${(n / total) * 100}%`;
  return (
    <div style={{ minWidth: 0, flex: 1 }}>
      <div className="hermod-run-seg" role="img" aria-label={`${counts.done} done, ${counts.running} working, ${counts.failed} failed, ${counts.skipped} skipped, ${counts.waiting} waiting`}>
        <i data-k="done" style={{ width: pct(counts.done) }} />
        <i data-k="running" style={{ width: pct(counts.running) }} />
        <i data-k="failed" style={{ width: pct(counts.failed) }} />
        <i data-k="skipped" style={{ width: pct(counts.skipped) }} />
      </div>
      {showCounts && (
        <div className="hermod-run-counts">
          <span><i data-k="done" />{counts.done} done</span>
          {counts.running > 0 && <span><i data-k="running" />{counts.running} working</span>}
          {counts.failed > 0 && <span><i data-k="failed" />{counts.failed} failed</span>}
          {counts.skipped > 0 && <span><i data-k="skipped" />{counts.skipped} skipped</span>}
          {counts.waiting > 0 && <span><i data-k="waiting" />{counts.waiting} waiting</span>}
        </div>
      )}
    </div>
  );
}

function Ring({ fraction }: { fraction: number }) {
  const r = 12;
  const c = 2 * Math.PI * r;
  return (
    <svg className="hermod-run-ring" viewBox="0 0 30 30" width={30} height={30} aria-hidden>
      <circle cx="15" cy="15" r={r} fill="none" stroke="var(--mantine-color-default-border)" strokeWidth="3" />
      <circle cx="15" cy="15" r={r} fill="none" stroke="var(--mantine-primary-color-filled)" strokeWidth="3" strokeLinecap="round"
        strokeDasharray={`${c * Math.min(1, Math.max(0, fraction))} ${c}`} transform="rotate(-90 15 15)" />
    </svg>
  );
}

interface RunStripProps {
  nodeIds: readonly string[];
  edges: readonly { id: string; source: string; target: string }[];
  schedule: FlowSchedule;
  /** Step names by node id, for "waiting on …". */
  names: Record<string, string>;
  compact?: boolean;
  onShowStep?: (nodeId: string) => void;
  onOpenRun?: (runId: string) => void;
}

/**
 * One sentence about the run on top of a scheduled flow's canvas, in place of
 * the "Live · read only" note: the run in progress and how far it is, or
 * between runs when the next one starts and how the last one went.
 */
export function RunStrip({ nodeIds, edges, schedule, names, compact, onShowStep, onOpenRun }: RunStripProps) {
  const { liveRun, shownRun, replay, follow } = useWorkflowStore(
    useShallow((s) => ({ liveRun: s.liveRun, shownRun: s.shownRun, replay: s.runReplay, follow: s.runFollow })),
  );
  const now = useNow(true, replay ? 80 : 1000);

  // A replay draws the run as it stood at each moment, then hands back to live.
  useEffect(() => {
    if (!replay) return;
    const t = replayMoment(replay, now);
    const end = replay.run.finished_at ?? replay.run.started_at;
    if (t >= end + 1200) {
      useWorkflowStore.setState({ runReplay: null, shownRun: useWorkflowStore.getState().liveRun });
      return;
    }
    useWorkflowStore.setState({ shownRun: runAt(replay.run, edges, Math.min(t, end)) });
  }, [replay, now, edges]);

  // When the next run is due the schedule moves on; read it again.
  const { nextRunAt, refetch } = schedule;
  useEffect(() => {
    if (nextRunAt && now > nextRunAt + 2000) void refetch?.();
  }, [now, nextRunAt, refetch]);

  const counts = useMemo(() => (shownRun ? runCounts(shownRun, nodeIds) : null), [shownRun, nodeIds]);

  if (replay && shownRun && counts) {
    const total = Math.max(1, (replay.run.finished_at ?? replay.run.started_at) - replay.run.started_at);
    const at = Math.min(total, replayMoment(replay, now) - replay.run.started_at);
    const factor = String(Math.round((replay.speed / replaySpeed(replay.run, 1)) * 10) / 10);
    return (
      <div className="hermod-run-strip" data-state="replay" data-testid="run-strip" aria-live="polite">
        <Text fw={600} c="blue.7" className="hermod-run-who">▶ Replaying the run of {clock(replay.run.started_at)}</Text>
        <Text size="sm" c="dimmed">{formatRunMs(at)} of {formatRunMs(total)}</Text>
        <RunBar counts={counts} showCounts={false} />
        <Group gap={6} wrap="nowrap" ml="auto">
          <SegmentedControl
            size="xs"
            aria-label="Replay speed"
            data={SPEEDS.map((v) => ({ value: v, label: `${v}×` }))}
            value={(SPEEDS as readonly string[]).includes(factor) ? factor : '1'}
            onChange={(v) => {
              const run = replay.run;
              const speed = replaySpeed(run, Number(v));
              // Keep the moment it is at; play on from there at the new speed.
              const playedFrom = now - (replayMoment(replay, now) - run.started_at) / speed;
              useWorkflowStore.setState({ runReplay: { run, speed, playedFrom } });
            }}
          />
          <Button size="compact-sm" variant="default" leftSection={<IconPlayerStop size={14} />}
            onClick={() => useWorkflowStore.setState({ runReplay: null, shownRun: useWorkflowStore.getState().liveRun })}>
            Back to live
          </Button>
        </Group>
      </div>
    );
  }

  const run = liveRun;
  const followSwitch = (
    <Switch size="xs" label="Follow" checked={follow} onChange={(e) => useWorkflowStore.setState({ runFollow: e.currentTarget.checked })}
      aria-label="Keep the working step in view" />
  );
  const openButton = run && onOpenRun && (
    <Button size="compact-sm" variant="default" onClick={() => onOpenRun(run.run_id)}>Open run</Button>
  );

  if (run && !isRunOver(run) && counts) {
    const long = runTakingLong(run, now);
    const skipped = skippedTick(run, nextRunAt, now);
    const working = Object.entries(run.steps).find(([, s]) => s.state === 'running');
    return (
      <div className="hermod-run-strip" data-state={long || skipped ? 'long' : 'running'} data-testid="run-strip" aria-live="polite">
        <Group gap={8} wrap="nowrap" className="hermod-run-who">
          <span className="hermod-run-pulse" data-tone={long || skipped ? 'warn' : undefined} aria-hidden />
          <Text fw={600}>{long ? 'Run taking longer than usual' : compact ? `Run in progress · ${elapsed(now - run.started_at)}` : 'Run in progress'}</Text>
        </Group>
        {!compact && (
          <Text size="sm" c="dimmed" className="hermod-run-meta">
            Started <b>{clock(run.started_at)}</b> · <b>{elapsed(now - run.started_at)}</b> elapsed
            {run.typical_ms ? <> · usually ~{formatRunMs(run.typical_ms)}</> : null}
            {skipped ? <> · the <b>{clockShort(skipped)}</b> run was skipped because this one is still going</> : null}
            {long && working ? <> · waiting on <b>{names[working[0]] ?? working[0]}</b></> : null}
          </Text>
        )}
        <RunBar counts={counts} showCounts={!compact} />
        <Group gap={8} wrap="nowrap" ml="auto">
          {long && working && onShowStep && (
            <Button size="compact-sm" variant="default" onClick={() => onShowStep(working[0])}>Show step</Button>
          )}
          {!compact && followSwitch}
          {openButton}
        </Group>
      </div>
    );
  }

  // Between runs.
  const gap = schedule.followingRunAt && nextRunAt ? schedule.followingRunAt - nextRunAt : null;
  const fraction = gap && nextRunAt ? 1 - (nextRunAt - now) / gap : 0;
  const every = describeSchedule(schedule.schedule);
  const failedStep = run?.status === 'failed' ? Object.entries(run.steps).find(([, s]) => s.state === 'failed') : undefined;
  return (
    <div className="hermod-run-strip" data-state={run?.status === 'failed' ? 'failed' : 'idle'} data-testid="run-strip" aria-live="polite">
      {nextRunAt ? (
        <Group gap={10} wrap="nowrap">
          <Ring fraction={fraction} />
          <div>
            <Text fw={600} className="hermod-run-who">Next run in {countdown(nextRunAt - now)}</Text>
            {!compact && <Text size="xs" c="dimmed">at <b>{clock(nextRunAt)}</b>{every ? ` · ${every}` : ''}</Text>}
          </div>
        </Group>
      ) : (
        <Text fw={600} className="hermod-run-who">{schedule.error ? 'Schedule cannot be read' : 'Waiting for the next run'}</Text>
      )}
      <div className="hermod-run-last">
        {run ? (
          <Text size="sm" c="dimmed">
            <span className="hermod-run-dot" data-tone={run.status === 'failed' ? 'err' : run.status === 'interrupted' ? 'warn' : 'ok'} aria-hidden>
              {run.status === 'failed' ? '✕' : run.status === 'interrupted' ? '!' : '✓'}
            </span>{' '}
            Last run <b>{compact ? clockShort(run.started_at) : clock(run.started_at)}</b>{' '}
            {run.status === 'failed' && failedStep
              ? <>failed at <b>{names[failedStep[0]] ?? failedStep[0]}</b>{!compact && failedStep[1].error ? `: ${failedStep[1].error}` : ''}</>
              : run.status === 'interrupted'
                ? <>was stopped after {formatRunMs((run.finished_at ?? run.started_at) - run.started_at)}</>
                : <>succeeded in <b>{formatRunMs((run.finished_at ?? run.started_at) - run.started_at)}</b>{!compact && counts ? ` · ${counts.done} steps · ${counts.skipped} skipped` : ''}</>}
          </Text>
        ) : (
          <Text size="sm" c="dimmed">No run since the flow started.</Text>
        )}
      </div>
      <Group gap={8} wrap="nowrap" ml="auto">
        {run && run.status === 'failed' && failedStep && onShowStep && (
          <Button size="compact-sm" variant="light" onClick={() => onShowStep(failedStep[0])}>Show where</Button>
        )}
        {run && isRunOver(run) && (
          <Tooltip label="Play the last run back on the canvas" withArrow>
            <Button size="compact-sm" variant="light" leftSection={<IconPlayerPlay size={14} />}
              onClick={() => useWorkflowStore.setState({ runReplay: { run, playedFrom: Date.now(), speed: replaySpeed(run, 1) } })}>
              {compact ? 'Replay' : 'Replay last run'}
            </Button>
          </Tooltip>
        )}
        {!compact && openButton}
      </Group>
    </div>
  );
}
