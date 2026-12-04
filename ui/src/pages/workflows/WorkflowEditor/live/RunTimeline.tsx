import { useMemo, useState } from 'react';
import { ScrollArea, Stack, Switch, Text, UnstyledButton } from '@mantine/core';
import { FillScrollArea } from '@/components/common/FillScrollArea';
import { useShallow } from 'zustand/react/shallow';
import { useWorkflowStore } from '../store/useWorkflowStore';
import { useNow } from '../nodes/stepRun';
import { formatRunMs, isRunOver, runCounts, stepRunView, type RunProgress, type StepViewState } from './runProgress';

interface Row {
  id: string;
  name: string;
  state: StepViewState;
  start: number;
  ms: number;
}

/** Where each state sorts: what ran, in the order it ran, then what has not. */
const ORDER: Record<StepViewState, number> = { done: 0, filtered: 0, failed: 0, running: 0, waiting: 1, skipped: 2 };

export function timelineRows(run: RunProgress, nodeIds: readonly string[], names: Record<string, string>, now: number): Row[] {
  return nodeIds
    .map((id) => {
      const view = stepRunView(run, id, now)!;
      return { id, name: names[id] ?? id, state: view.state, start: run.steps[id]?.started_at ?? 0, ms: view.ms };
    })
    .sort((a, b) => ORDER[a.state] - ORDER[b.state] || a.start - b.start);
}

const ICON: Record<StepViewState, string> = { done: '✓', filtered: '✓', failed: '✕', running: '', waiting: '', skipped: '–' };

function Timeline({ run, nodeIds, names, onShowStep, max }: {
  run: RunProgress; nodeIds: readonly string[]; names: Record<string, string>; onShowStep?: (id: string) => void; max?: number;
}) {
  const now = useNow(!isRunOver(run), 250);
  const rows = useMemo(() => timelineRows(run, nodeIds, names, now), [run, nodeIds, names, now]);
  const end = run.finished_at ?? now;
  const span = Math.max(1, end - run.started_at);
  const shown = max ? rows.slice(0, max) : rows;
  return (
    <ul className="hermod-run-timeline" aria-label="Steps of this run">
      {shown.map((r) => {
        const left = r.start ? ((r.start - run.started_at) / span) * 100 : 0;
        const width = (r.ms / span) * 100;
        const timed = r.state === 'done' || r.state === 'filtered' || r.state === 'failed' || r.state === 'running';
        return (
          <li key={r.id} data-state={r.state}>
            <button type="button" onClick={() => onShowStep?.(r.id)} title={`Show ${r.name} on the canvas`}>
            <span className="ic" data-state={r.state} aria-hidden>
              {r.state === 'running' ? <span className="hermod-run-spin" style={{ width: 8, height: 8 }} /> : ICON[r.state]}
            </span>
            <span className="nm">{r.name}</span>
            <span className="g">{timed && <i data-state={r.state} style={{ left: `${Math.min(97, left)}%`, width: `${Math.min(100 - left, width)}%` }} />}</span>
            <span className="t">{timed ? formatRunMs(r.ms) : r.state}</span>
            </button>
          </li>
        );
      })}
    </ul>
  );
}

function Header({ run, nodeIds }: { run: RunProgress; nodeIds: readonly string[] }) {
  const now = useNow(!isRunOver(run), 1000);
  const counts = runCounts(run, nodeIds);
  const over = isRunOver(run);
  const took = (run.finished_at ?? now) - run.started_at;
  const time = new Date(run.started_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  return (
    <Text size="xs" c="dimmed">
      {over ? `Last run ${time} · ${run.status} in ${formatRunMs(took)}` : `Started ${time} · ${formatRunMs(took)} so far`}
      {` · ${counts.done} of ${nodeIds.length} done`}
      {counts.failed ? ` · ${counts.failed} failed` : ''}
    </Text>
  );
}

interface RunTimelineProps {
  nodeIds: readonly string[];
  names: Record<string, string>;
  onShowStep?: (id: string) => void;
}

/** This run, step by step on one time axis, beside the canvas. */
export function RunPanel({ nodeIds, names, onShowStep }: RunTimelineProps) {
  const run = useWorkflowStore((s) => s.shownRun);
  if (!run) return null;
  return (
    <aside className="hermod-run-panel" aria-label={isRunOver(run) ? 'Last run' : 'This run'} data-testid="run-panel">
      <Stack gap={2} p="sm" pb={6}>
        <Text fw={600} size="sm">{isRunOver(run) ? 'Last run' : 'This run'}</Text>
        <Header run={run} nodeIds={nodeIds} />
      </Stack>
      <FillScrollArea px="xs" pb="xs">
        <Timeline run={run} nodeIds={nodeIds} names={names} onShowStep={onShowStep} />
      </FillScrollArea>
    </aside>
  );
}

/**
 * The same list on a phone, as a sheet over the foot of the canvas: folded it
 * shows how far the run is, open it lists the steps.
 */
export function RunSheet({ nodeIds, names, onShowStep }: RunTimelineProps) {
  const { run, follow } = useWorkflowStore(useShallow((s) => ({ run: s.shownRun, follow: s.runFollow })));
  const [open, setOpen] = useState(false);
  if (!run) return null;
  return (
    <section className="hermod-run-sheet" data-open={open || undefined} aria-label={isRunOver(run) ? 'Last run' : 'This run'} data-testid="run-sheet">
      <div>
        <UnstyledButton onClick={() => setOpen((o) => !o)} aria-expanded={open} px="md" pb={open ? 4 : 10} w="100%">
          <div className="grab" />
          <Text fw={600} size="sm">{isRunOver(run) ? 'Last run' : 'This run'}</Text>
          <Header run={run} nodeIds={nodeIds} />
        </UnstyledButton>
        {open && !isRunOver(run) && (
          <Switch size="xs" mx="md" mb={4} label="Follow the working step" checked={follow}
            onChange={(e) => useWorkflowStore.setState({ runFollow: e.currentTarget.checked })} />
        )}
      </div>
      {open && (
        // A grid row, not a flex item: the sheet has only a max-height, and a
        // scroll area's viewport needs a definite height to scroll in, which a
        // grid track sized against that max-height gives it and flex does not.
        <ScrollArea px="xs" pb="md">
          <Timeline run={run} nodeIds={nodeIds} names={names} onShowStep={onShowStep} />
        </ScrollArea>
      )}
    </section>
  );
}
