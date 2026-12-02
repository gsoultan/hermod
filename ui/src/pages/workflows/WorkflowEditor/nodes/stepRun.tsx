import { useEffect, useState } from 'react';
import { Text } from '@mantine/core';
import { useShallow } from 'zustand/react/shallow';
import { useWorkflowStore } from '../store/useWorkflowStore';
import { formatRunMs, stepRunView, type StepRunView } from '../live/runProgress';

/** Wall time now, ticking only while active, so idle cards never re-render. */
export function useNow(active: boolean, everyMs = 250): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) return;
    const tick = () => setNow(Date.now());
    // Catch up at once when a run starts, rather than one interval late.
    const first = setTimeout(tick, 0);
    const t = setInterval(tick, everyMs);
    return () => {
      clearTimeout(first);
      clearInterval(t);
    };
  }, [active, everyMs]);
  return now;
}

/**
 * What a step is doing in the run the canvas draws, or did in the last one;
 * null when the canvas draws no run (a streaming flow, the editor, a test
 * simulation), so the card keeps its counters. Selected field by field, so a
 * status frame re-renders only the cards whose step changed.
 */
export function useStepRun(id: string): (StepRunView & { usualMs: number }) | null {
  const sel = useWorkflowStore(
    useShallow((s) => {
      const run = s.runView && !s.testResults ? s.shownRun : null;
      const st = run?.steps[id];
      return {
        drawn: !!run,
        last: run ? run.status !== 'running' : false,
        state: st?.state,
        startedAt: st?.started_at,
        durationMs: st?.duration_ms ?? 0,
        count: st?.count,
        error: st?.error,
        usualNs: s.nodeLatencies[id] ?? 0,
      };
    }),
  );
  const now = useNow(sel.state === 'running');
  if (!sel.drawn) return null;
  const view = stepRunView(
    {
      run_id: '',
      started_at: 0,
      status: sel.last ? 'succeeded' : 'running',
      steps: sel.state ? { [id]: { state: sel.state, started_at: sel.startedAt, duration_ms: sel.durationMs, count: sel.count, error: sel.error } } : {},
    },
    id,
    now,
  );
  return view && { ...view, usualMs: sel.usualNs / 1e6 };
}

/** The corner of a card on a run: running with its timer, done in so long, failed, skipped, waiting. */
export function RunBadge({ view }: { view: StepRunView }) {
  const text =
    view.state === 'running' ? `Running ${formatRunMs(view.ms)}`
    : view.state === 'failed' ? `Failed ${formatRunMs(view.ms)}`
    : view.state === 'done' || view.state === 'filtered' ? `✓ ${formatRunMs(view.ms)}`
    : view.state === 'skipped' ? 'Skipped'
    : 'Waiting';
  return (
    <span
      className="hermod-run-badge"
      data-state={view.state}
      data-last={view.last && view.state !== 'failed' ? '' : undefined}
      data-testid="step-run-badge"
      role="status"
      aria-label={`${view.last ? 'Last run: ' : ''}${text.replace('✓', 'done in')}`}
    >
      {view.state === 'running' && <span className="hermod-run-spin" aria-hidden />}
      {view.state === 'failed' && <span aria-hidden>✕</span>}
      {text}
    </span>
  );
}

/** The card's foot on a run: why it failed, what it is usually, what it did. */
export function RunFoot({ view, usualMs }: { view: StepRunView; usualMs: number }) {
  if (view.state === 'failed' && view.error) {
    return <Text size="xs" c="red.7" lineClamp={2} title={view.error}>{view.error}</Text>;
  }
  const line =
    view.state === 'running' ? (usualMs > 0 ? `Usually ~${formatRunMs(usualMs)}` : 'Working…')
    : view.state === 'filtered' ? 'Filtered the record out'
    : view.state === 'skipped' ? (view.last ? 'Not run last time' : 'Not on this run’s path')
    : view.state === 'waiting' ? 'Not reached yet'
    : view.count && view.count > 1 ? `Ran ${view.count} times`
    : view.last ? 'Last run' : 'Done';
  return <Text size="xs" c="dimmed" truncate>{line}</Text>;
}
