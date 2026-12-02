/**
 * A run of a workflow as the canvas draws it. The engine records the run in
 * progress (or the last one) on every status frame — each step's state and
 * time, the records that crossed each line, how it ended — and everything here
 * is read from that record.
 *
 * Before it, a frame carried only lifetime counters and rates, and a scheduled
 * run whose steps take milliseconds finished between two frames: every step
 * read "1 processed", every line "0/s", and the flow looked idle while it ran.
 */

export type RunStatus = 'running' | 'succeeded' | 'failed' | 'interrupted';
export type RunStepState = 'running' | 'done' | 'failed' | 'filtered' | 'skipped';

/** What one step did in a run (telemetry.RunStep). */
export interface RunStep {
  state: RunStepState;
  /** Unix ms. */
  started_at?: number;
  duration_ms: number;
  /** Times it ran in this run: more than one past a fan-out. */
  count?: number;
  error?: string;
}

/** One run (telemetry.RunProgress). */
export interface RunProgress {
  run_id: string;
  started_at: number;
  /** Unix ms; absent while it runs. */
  finished_at?: number;
  status: RunStatus;
  steps: Record<string, RunStep>;
  /** Records that crossed each line, by canvas edge ID. */
  edges?: Record<string, number>;
  /** How long a run usually takes, from the runs before; absent before the first. */
  typical_ms?: number;
}

/** A step's state as the card shows it; `waiting` is not reached yet. */
export type StepViewState = RunStepState | 'waiting';

export interface StepRunView {
  state: StepViewState;
  /** Run time; for a running step, time so far. */
  ms: number;
  error?: string;
  count?: number;
  /** The view is of the last run, not one in progress. */
  last: boolean;
}

export type EdgeRunState =
  /** A record crossed it. */
  | 'crossed'
  /** It crossed into the step working now. */
  | 'transit'
  /** It led into a step that failed. */
  | 'failed'
  /** Not reached yet. */
  | 'pending'
  /** Its branch was not taken. */
  | 'nottaken'
  /** Between runs: the last run crossed it, or did not. */
  | 'last'
  | 'lastnot';

export const isRunOver = (run: RunProgress) => run.status !== 'running';

/** What a step is doing in the run, or did in the last; null without a run. */
export function stepRunView(run: RunProgress | null | undefined, nodeId: string, now: number): StepRunView | null {
  if (!run) return null;
  const last = isRunOver(run);
  const step = run.steps[nodeId];
  if (!step) return { state: last ? 'skipped' : 'waiting', ms: 0, last };
  const ms = step.state === 'running' && step.started_at ? Math.max(0, now - step.started_at) : step.duration_ms;
  return { state: step.state, ms, error: step.error, count: step.count, last };
}

/** How a line is drawn for the run. */
export function edgeRunState(run: RunProgress, edge: { id: string; source: string; target: string }): EdgeRunState {
  const crossed = (run.edges?.[edge.id] ?? 0) > 0;
  const target = run.steps[edge.target]?.state;
  if (isRunOver(run)) {
    if (!crossed) return 'lastnot';
    return target === 'failed' ? 'failed' : 'last';
  }
  if (crossed) {
    if (target === 'failed') return 'failed';
    return target === 'running' || target === undefined ? 'transit' : 'crossed';
  }
  const source = run.steps[edge.source]?.state;
  // The step before it is finished and sent nothing this way: the branch
  // was not taken, or it failed or filtered the record.
  if (target === 'skipped' || (source && source !== 'running')) return 'nottaken';
  return 'pending';
}

export interface RunCounts {
  done: number;
  running: number;
  failed: number;
  skipped: number;
  waiting: number;
}

/** The run's steps by state. A filtered step finished its work, so it is done. */
export function runCounts(run: RunProgress, nodeIds: readonly string[]): RunCounts {
  const counts: RunCounts = { done: 0, running: 0, failed: 0, skipped: 0, waiting: 0 };
  const over = isRunOver(run);
  for (const id of nodeIds) {
    const state = run.steps[id]?.state;
    if (state === 'done' || state === 'filtered') counts.done++;
    else if (state === 'running') counts.running++;
    else if (state === 'failed') counts.failed++;
    else if (state === 'skipped' || over) counts.skipped++;
    else counts.waiting++;
  }
  return counts;
}

/**
 * The run as it stood at moment t, rebuilt from its step times: what Replay
 * plays. A step started by t is running until its time is up, then shows
 * what it did; a line is crossed once the step before it has finished.
 */
export function runAt(run: RunProgress, edges: readonly { id: string; source: string }[], t: number): RunProgress {
  const finishedAt = run.finished_at ?? t;
  const steps: Record<string, RunStep> = {};
  const finished = new Set<string>();
  for (const [id, step] of Object.entries(run.steps)) {
    if (step.state === 'skipped') {
      if (t >= finishedAt) steps[id] = step;
      continue;
    }
    const start = step.started_at ?? run.started_at;
    if (start > t) continue;
    if (start + step.duration_ms <= t) {
      steps[id] = step;
      finished.add(id);
    } else {
      steps[id] = { ...step, state: 'running', duration_ms: 0 };
    }
  }
  const crossed: Record<string, number> = {};
  for (const e of edges) {
    const n = run.edges?.[e.id];
    if (n && finished.has(e.source)) crossed[e.id] = n;
  }
  const over = t >= finishedAt;
  return {
    ...run,
    status: over ? run.status : 'running',
    finished_at: over ? run.finished_at : undefined,
    steps,
    edges: crossed,
  };
}

/** A duration as a person reads it: 84 ms, 1.8 s, 2m 5s. */
export function formatRunMs(ms: number): string {
  const v = Math.max(0, Math.round(ms));
  if (v < 1000) return `${v} ms`;
  if (v < 60_000) return `${(v / 1000).toFixed(1)} s`;
  const s = Math.floor(v / 1000);
  const m = Math.floor(s / 60);
  if (m < 60) return s % 60 ? `${m}m ${s % 60}s` : `${m}m`;
  const h = Math.floor(m / 60);
  return m % 60 ? `${h}h ${m % 60}m` : `${h}h`;
}

/** A run is taking long past twice its usual time (and at least ten seconds more). */
export function runTakingLong(run: RunProgress, now: number): boolean {
  if (isRunOver(run) || !run.typical_ms) return false;
  const elapsed = now - run.started_at;
  return elapsed > Math.max(run.typical_ms * 2, run.typical_ms + 10_000);
}

/**
 * The scheduled time a run in progress has made the schedule skip: the cron
 * source fires no second run while one is going. Null when none was.
 */
export function skippedTick(run: RunProgress, nextRunAt: number | null, now: number): number | null {
  if (isRunOver(run) || nextRunAt == null) return null;
  return nextRunAt > run.started_at && nextRunAt <= now ? nextRunAt : null;
}

/** The last run playing back on the canvas. */
export interface RunReplay {
  run: RunProgress;
  /** Wall-clock ms when playback began. */
  playedFrom: number;
  /** 1 plays at the speed it ran. */
  speed: number;
}

/** How far into a run its replay is at wall time now. */
export function replayMoment(replay: RunReplay, now: number): number {
  return replay.run.started_at + (now - replay.playedFrom) * replay.speed;
}
