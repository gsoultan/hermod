import { describe, expect, it } from 'vitest';
import {
  edgeRunState,
  formatRunMs,
  runAt,
  runCounts,
  runTakingLong,
  stepRunView,
  skippedTick,
  type RunProgress,
} from '@/pages/workflows/WorkflowEditor/live/runProgress';

const T0 = Date.UTC(2026, 11, 2, 1, 30, 0);

// S -> C, C -true-> X -> Y, C -false-> Z
const EDGES = [
  { id: 'sc', source: 'S', target: 'C' },
  { id: 'cx', source: 'C', target: 'X' },
  { id: 'xy', source: 'X', target: 'Y' },
  { id: 'cz', source: 'C', target: 'Z' },
];

function running(): RunProgress {
  return {
    run_id: 'r1',
    started_at: T0,
    status: 'running',
    steps: {
      S: { state: 'done', started_at: T0, duration_ms: 0 },
      C: { state: 'done', started_at: T0 + 2, duration_ms: 1 },
      X: { state: 'running', started_at: T0 + 5, duration_ms: 0 },
      Z: { state: 'skipped', duration_ms: 0 },
    },
    edges: { sc: 1, cx: 1 },
    typical_ms: 14_000,
  };
}

function finished(): RunProgress {
  return {
    ...running(),
    status: 'succeeded',
    finished_at: T0 + 14_200,
    steps: {
      ...running().steps,
      X: { state: 'done', started_at: T0 + 5, duration_ms: 400 },
      Y: { state: 'done', started_at: T0 + 410, duration_ms: 66 },
    },
    edges: { sc: 1, cx: 1, xy: 1 },
  };
}

describe('stepRunView', () => {
  it('says what each step is doing in the run in progress', () => {
    const run = running();
    expect(stepRunView(run, 'X', T0 + 1805)).toMatchObject({ state: 'running', ms: 1800 });
    expect(stepRunView(run, 'C', T0 + 1805)).toMatchObject({ state: 'done', ms: 1 });
    expect(stepRunView(run, 'Z', T0 + 1805)).toMatchObject({ state: 'skipped' });
    // Not reached yet.
    expect(stepRunView(run, 'Y', T0 + 1805)).toMatchObject({ state: 'waiting' });
  });

  it('says what each step did in the last run once it is over', () => {
    const run = finished();
    expect(stepRunView(run, 'X', T0 + 60_000)).toMatchObject({ state: 'done', ms: 400, last: true });
    expect(stepRunView(run, 'Z', T0 + 60_000)).toMatchObject({ state: 'skipped', last: true });
  });

  it('is null without a run, so the card keeps its counters', () => {
    expect(stepRunView(null, 'X', T0)).toBeNull();
  });
});

describe('edgeRunState', () => {
  it('draws the line into the working step as crossing, the rest as crossed, waiting or not taken', () => {
    const run = running();
    const at = (id: string) => edgeRunState(run, EDGES.find((e) => e.id === id)!);
    expect(at('sc')).toBe('crossed');
    expect(at('cx')).toBe('transit');
    expect(at('xy')).toBe('pending');
    expect(at('cz')).toBe('nottaken');
  });

  it('draws the line into a failed step as failed', () => {
    const run = running();
    run.steps.X = { state: 'failed', started_at: T0 + 5, duration_ms: 2100, error: 'deadlock detected' };
    expect(edgeRunState(run, EDGES[1])).toBe('failed');
  });

  it('keeps the last run\'s path between runs', () => {
    const run = finished();
    expect(edgeRunState(run, EDGES[2])).toBe('last');
    expect(edgeRunState(run, EDGES[3])).toBe('lastnot');
  });

  it('a line whose source finished without sending along it was not taken, even before its target is marked', () => {
    const run = running();
    delete run.steps.Z;
    expect(edgeRunState(run, EDGES[3])).toBe('nottaken');
  });
});

describe('runCounts', () => {
  it('counts the steps of the run by state, unreached ones as waiting', () => {
    expect(runCounts(running(), ['S', 'C', 'X', 'Y', 'Z'])).toEqual({ done: 2, running: 1, failed: 0, skipped: 1, waiting: 1 });
  });

  it('counts a step not reached by a finished run as skipped', () => {
    expect(runCounts(finished(), ['S', 'C', 'X', 'Y', 'Z', 'Q'])).toEqual({ done: 4, running: 0, failed: 0, skipped: 2, waiting: 0 });
  });
});

describe('runAt (replay)', () => {
  it('rebuilds the run as it stood at a moment, from its step times', () => {
    const run = finished();
    const mid = runAt(run, EDGES, T0 + 100);
    expect(mid.status).toBe('running');
    expect(mid.steps.X.state).toBe('running');
    expect(mid.steps.Y).toBeUndefined();
    expect(mid.edges?.cx).toBe(1);
    expect(mid.edges?.xy).toBeUndefined();

    const end = runAt(run, EDGES, T0 + 14_200);
    expect(end.status).toBe('succeeded');
    expect(end.steps.Y.state).toBe('done');
    expect(end.edges?.xy).toBe(1);
  });
});

describe('formatRunMs', () => {
  it('reads as a person would', () => {
    expect(formatRunMs(0)).toBe('0 ms');
    expect(formatRunMs(84)).toBe('84 ms');
    expect(formatRunMs(1800)).toBe('1.8 s');
    expect(formatRunMs(14_200)).toBe('14.2 s');
    expect(formatRunMs(125_000)).toBe('2m 5s');
  });
});

describe('runTakingLong', () => {
  it('flags a run past twice its usual time', () => {
    expect(runTakingLong(running(), T0 + 10_000)).toBe(false);
    expect(runTakingLong(running(), T0 + 41_000)).toBe(true);
    expect(runTakingLong({ ...running(), typical_ms: undefined }, T0 + 41_000)).toBe(false);
  });
});

describe('skippedTick', () => {
  it('names the scheduled run a long run made the schedule skip', () => {
    const next = T0 + 5 * 60_000;
    expect(skippedTick(running(), next, T0 + 4 * 60_000)).toBeNull();
    expect(skippedTick(running(), next, T0 + 5 * 60_000 + 20_000)).toBe(next);
    expect(skippedTick(finished(), next, T0 + 5 * 60_000 + 20_000)).toBeNull();
  });
});
