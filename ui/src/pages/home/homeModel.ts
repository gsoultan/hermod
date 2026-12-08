import type { DashboardStats } from '@/hooks/useDashboardStream';
import type { Workflow } from '@/types';
import { normalizeWorkflowStatus } from '@/utils/workflowStatus';
import type { Tone } from '@/components/rows';
import type { Waiting } from '@/lib/approvals';
import { errorsSummary, homeErrorLine, needsFixing, sortErrors, type WorkflowError } from '@/lib/workflowErrors';

/**
 * What Home says, kept as plain functions so the words can be tested
 * without rendering anything.
 */

export function greeting(now: Date, username?: string | null): string {
  const h = now.getHours();
  const part = h < 12 ? 'morning' : h < 18 ? 'afternoon' : 'evening';
  return username ? `Good ${part}, ${username}` : `Good ${part}`;
}

const perSecond = (mps: number) => {
  if (mps <= 0) return 'nothing moving';
  const n = mps >= 10 ? Math.round(mps) : Number(mps.toFixed(1));
  return `${n.toLocaleString('en-US')} events/s`;
};

/** The line under the greeting: how many flows, how many run, how fast. */
export function statusLine(stats: DashboardStats, mps: number): string {
  const total = stats.total_workflows;
  return `${total.toLocaleString('en-US')} ${total === 1 ? 'flow' : 'flows'} · ${stats.active_workflows.toLocaleString('en-US')} running · ${perSecond(mps)}`;
}

/** At most `n` points, each the average of its share of the readings. */
export function downsample(points: number[], n: number): number[] {
  if (points.length <= n) return points;
  const size = points.length / n;
  return Array.from({ length: n }, (_, i) => {
    const part = points.slice(Math.round(i * size), Math.round((i + 1) * size));
    return part.reduce((a, b) => a + b, 0) / part.length;
  });
}

/** A reading against its hour's average; within 3% reads as steady. */
export function versusAverage(current: number, hour: number[]): { text: string; tone: 'up' | 'down' | 'flat' } | null {
  if (hour.length === 0 || current <= 0) return null;
  const avg = hour.reduce((a, b) => a + b, 0) / hour.length;
  if (avg <= 0) return null;
  const pct = Math.round(((current - avg) / avg) * 100);
  if (Math.abs(pct) < 3) return { text: 'steady', tone: 'flat' };
  return pct > 0 ? { text: `+${pct}% vs the last hour`, tone: 'up' } : { text: `−${-pct}% vs the last hour`, tone: 'down' };
}

/** The running flow with the most messages waiting at its source, if any wait. */
export function worstLag(workflows: Workflow[]): { name: string; lag: number } | null {
  let worst: { name: string; lag: number } | null = null;
  for (const f of workflows) {
    const lag = f.total_lag ?? 0;
    if (f.active && lag > 0 && (!worst || lag > worst.lag)) worst = { name: f.name, lag };
  }
  return worst;
}

export interface AttentionItem {
  key: string;
  tone: Tone;
  title: string;
  detail: string;
  action: { label: string; to: string; params?: Record<string, string>; search?: Record<string, string> };
}

interface AttentionInput {
  workflows: Pick<Workflow, 'id' | 'name' | 'active' | 'status'>[];
  stats: DashboardStats;
  deadLettersQueued: number;
  /** What waits for this person's decision (lib/approvals). */
  waiting: Waiting;
  /** The open problems of Activity › Errors (lib/workflowErrors). */
  errors?: WorkflowError[];
  now?: Date;
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

/** A flow that is switched on but not running is stopped, whatever the engine calls it. */
export function isStopped(wf: Pick<Workflow, 'active' | 'status'>): boolean {
  if (!wf.active) return false;
  const { color } = normalizeWorkflowStatus(wf.status);
  return color === 'red';
}

/** The problems Home shows under its errors row: what needs fixing first, at most three. */
export function topProblems(errors: WorkflowError[], now: Date, n = 3): WorkflowError[] {
  return sortErrors(errors.filter((e) => needsFixing(e, now)), now).slice(0, n);
}

/**
 * The short list at the top of Home: each entry is one thing a person can
 * do something about, with the one button that does it. Failing and stopped
 * flows come first because they are the reason most people open Hermod; what
 * waits for your decision comes next, because nothing moves until you decide.
 * Each kind of approval gets its own row, worded for what approving it does.
 */
export function attentionItems({ workflows, stats, deadLettersQueued, waiting, errors = [], now = new Date() }: AttentionInput): AttentionItem[] {
  const items: AttentionItem[] = [];
  // Every failing or stopped flow Errors knows about, in one row.
  const line = homeErrorLine(errorsSummary(errors, now));
  if (line) {
    items.push({
      key: 'errors',
      tone: 'err',
      title: line.title,
      detail: line.detail,
      action: { label: 'See the errors', to: '/activity', search: { tab: 'errors' } },
    });
  }
  const listed = new Set(errors.filter((e) => needsFixing(e, now)).map((e) => e.workflow_id));
  for (const wf of workflows) {
    if (!isStopped(wf)) continue;
    // Missing changes wait on a choice only the flow page offers, so they keep
    // their own row even when Errors lists the flow.
    if (normalizeWorkflowStatus(wf.status).label === 'Changes missing') {
      items.push({
        key: `wf-${wf.id}`,
        tone: 'err',
        title: `${wf.name} stopped: changes are missing`,
        detail: "Its source's change log no longer holds the changes it was due to read. Re-read the table or continue with the gap.",
        action: { label: 'Choose what to do', to: `/workflows/${wf.id}` },
      });
      continue;
    }
    // A flow that stopped before Errors recorded it still gets its own row.
    if (listed.has(wf.id)) continue;
    items.push({
      key: `wf-${wf.id}`,
      tone: 'err',
      title: `${wf.name} stopped`,
      detail: normalizeWorkflowStatus(wf.status).label === 'Error'
        ? 'A step failed. Open the flow to see which, and why.'
        : `Reported as ${normalizeWorkflowStatus(wf.status).label.toLowerCase()}. Open the flow to see why.`,
      action: { label: 'Fix it', to: `/workflows/${wf.id}` },
    });
  }
  if (waiting.releases > 0) {
    items.push({
      key: 'releases',
      tone: 'info',
      title: `${plural(waiting.releases, 'release', 'releases')} waiting to go live`,
      detail: 'Flow versions sent from another environment. They go live here when you approve.',
      action: { label: 'Review', to: '/approvals', search: { tab: 'releases' } },
    });
  }
  if (waiting.requests > 0) {
    items.push({
      key: 'vhost-requests',
      tone: 'info',
      title: `${plural(waiting.requests, 'connected environment asks', 'connected environments ask')} to add a virtual host`,
      detail: 'Allow it and releases can be sent into that virtual host too.',
      action: { label: 'Review', to: '/approvals', search: { tab: 'releases' } },
    });
  }
  if (waiting.held > 0) {
    items.push({
      key: 'held',
      tone: 'info',
      title: `${plural(waiting.held, 'message', 'messages')} held for your approval`,
      detail: 'An Approval step in a running flow holds it until someone lets it continue.',
      action: { label: 'Review', to: '/approvals', search: { tab: 'held' } },
    });
  }
  if (deadLettersQueued > 0) {
    items.push({
      key: 'dead-letters',
      tone: 'err',
      title: `${plural(deadLettersQueued, 'message is', 'messages are')} waiting in Dead letters`,
      detail: 'Each one failed at a step or a sink. Retry sends them again from where they failed.',
      action: { label: 'Retry them', to: '/activity', search: { tab: 'dead-letters' } },
    });
  }
  if (stats.circuit_breakers_open > 0) {
    items.push({
      key: 'breakers',
      tone: 'err',
      title: `${plural(stats.circuit_breakers_open, 'sink', 'sinks')} stopped accepting writes`,
      detail: 'The circuit breaker opened after repeated failures. It closes again on its own once the sink answers.',
      action: { label: 'See which', to: '/activity', search: { tab: 'health' } },
    });
  }
  if (stats.backpressure >= 0.8) {
    items.push({
      key: 'backpressure',
      tone: 'warn',
      title: `A sink buffer is ${Math.round(stats.backpressure * 100)}% full`,
      detail: 'The sink is slower than its source. Messages queue up until it catches up.',
      action: { label: 'See which', to: '/activity', search: { tab: 'health' } },
    });
  }
  return items;
}

/** Nothing connected and no flow yet: Home turns into the three-step start. */
export function isFirstRun(stats: DashboardStats, workflows: unknown[]): boolean {
  return workflows.length === 0 && stats.total_sources === 0 && stats.total_sinks === 0 && stats.total_workflows === 0;
}
