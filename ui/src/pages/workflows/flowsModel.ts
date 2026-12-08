import type { Workflow } from '@/types';
import { isStopped } from '@/pages/home/homeModel';

/** The words on a Flows row and the one filter, as plain functions. */

type NodeLike = { type?: string; config?: Record<string, unknown>; data?: Record<string, unknown> };

// A saved step keeps its label in config; the canvas keeps it in data.
const nodeName = (n: NodeLike) => String(n.config?.label || n.data?.label || n.data?.name || 'Untitled');

/** "orders-db → snowflake": the first source and every sink, by their labels on the diagram. */
export function fromTo(wf: Pick<Workflow, 'nodes'>): string {
  const nodes: NodeLike[] = Array.isArray(wf.nodes) ? wf.nodes : [];
  if (nodes.length === 0) return 'No steps yet';
  const source = nodes.find((n) => n.type === 'source');
  const sinks = nodes.filter((n) => n.type === 'sink');
  const from = source ? nodeName(source) : 'no source yet';
  const to = sinks.length > 0 ? sinks.map(nodeName).join(', ') : 'no sink yet';
  return `${from} → ${to}`;
}

export type FlowFilter = 'all' | 'running' | 'problems' | 'off';

export const FLOW_FILTERS: { value: FlowFilter; label: string }[] = [
  { value: 'all', label: 'All' },
  { value: 'running', label: 'Running' },
  { value: 'problems', label: 'Needs attention' },
  { value: 'off', label: 'Off' },
];

export function matchesFilter(wf: Pick<Workflow, 'active' | 'status'>, filter: FlowFilter): boolean {
  switch (filter) {
    case 'all': return true;
    case 'off': return !wf.active;
    case 'problems': return isStopped(wf);
    case 'running': return wf.active && !isStopped(wf);
  }
}

/** One end of a flow's route: the connection's name and type, as the list shows it. */
export interface FlowEnd { name: string; type?: string }

type RouteNode = { type?: string; ref_id?: string; config?: Record<string, unknown>; data?: Record<string, unknown> };

function endOf(node: RouteNode, connections: Record<string, { name: string; type?: string }>): FlowEnd {
  const conn = node.ref_id ? connections[node.ref_id] : undefined;
  if (conn) return { name: conn.name, type: conn.type };
  const label = node.config?.label || node.data?.label || node.data?.name;
  return { name: label ? String(label) : 'Untitled', type: undefined };
}

/**
 * A flow's route for the Flows table: its source and first sink, named by the
 * connections they use, and how many more sinks there are. A step whose
 * connection is gone falls back to its own label.
 */
export function flowEnds(
  wf: { nodes?: unknown[] },
  connections: Record<string, { name: string; type?: string }>,
): { from: FlowEnd | null; to: FlowEnd | null; moreSinks: number } {
  const nodes = (Array.isArray(wf.nodes) ? wf.nodes : []) as RouteNode[];
  const source = nodes.find((n) => n.type === 'source');
  const sinks = nodes.filter((n) => n.type === 'sink');
  return {
    from: source ? endOf(source, connections) : null,
    to: sinks.length > 0 ? endOf(sinks[0], connections) : null,
    moreSinks: Math.max(0, sinks.length - 1),
  };
}

/** Each flow's processed count at one moment. */
export interface ProcessedReading { at: number; processed: Record<string, number> }

/**
 * Messages per second for each flow, from two readings of its processed
 * count. A flow in only one reading, or whose count went down (its engine
 * restarted), gets no rate rather than a wrong one.
 */
export function flowRates(before: ProcessedReading | null, after: ProcessedReading): Record<string, number> {
  if (!before || after.at <= before.at) return {};
  const seconds = (after.at - before.at) / 1000;
  const rates: Record<string, number> = {};
  for (const [id, now] of Object.entries(after.processed)) {
    const then = before.processed[id];
    if (then === undefined || now < then) continue;
    rates[id] = Math.round((now - then) / seconds);
  }
  return rates;
}

/** "just now", "42 s ago", "12 min ago", "3 h ago", "yesterday", "3 days ago"; a dash for never. */
export function ago(at: number | undefined, now: number): string {
  if (at === undefined) return '—';
  const s = Math.max(0, Math.round((now - at) / 1000));
  if (s < 10) return 'just now';
  if (s < 60) return `${s} s ago`;
  const min = Math.floor(s / 60);
  if (min < 60) return `${min} min ago`;
  const h = Math.floor(min / 60);
  if (h < 24) return `${h} h ago`;
  const days = Math.floor(h / 24);
  return days === 1 ? 'yesterday' : `${days} days ago`;
}

/** "1,284/s"; a dash when there is no reading yet. */
export function rateText(perSecond: number | undefined): string {
  return perSecond === undefined ? '—' : `${perSecond.toLocaleString('en-US')}/s`;
}
