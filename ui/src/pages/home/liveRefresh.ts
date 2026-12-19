import { useEffect, useRef } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { EMPTY_STATS, type DashboardStats, type StreamState } from '@/hooks/useDashboardStream';
import { homeWorkflowsQuery } from '@/lib/pageQueries';

/**
 * Home's lists follow the status socket.
 *
 * The socket sends the platform's counts every five seconds. When a count that
 * a list on Home depends on moves (a flow started, stopped or failed, an error
 * was counted), that list is fetched again at once. The timers stay as a
 * safety net, slow while the socket is live and at their old rate while it is
 * down, so a dropped socket never leaves Home frozen.
 */

/** How often Home's lists poll while the socket is live. */
export const HOME_POLL_WHILE_LIVE_MS = 5 * 60_000;

/** A list's poll interval: its old rate unless the socket is live. */
export function homePoll(connection: StreamState, offlineMs: number): number {
  return connection === 'live' ? HOME_POLL_WHILE_LIVE_MS : offlineMs;
}

export type HomeList = 'flows' | 'errors' | 'dead-letters' | 'events';

const FLOW_COUNTS = ['active_workflows', 'failed_workflows', 'total_workflows'] as const;

/** The lists on Home that two consecutive frames say are out of date. */
export function changedOnHome(prev: DashboardStats | null, next: DashboardStats): HomeList[] {
  if (!prev) return [];
  const out: HomeList[] = [];
  if (FLOW_COUNTS.some((k) => prev[k] !== next[k])) out.push('flows');
  if (prev.total_errors !== next.total_errors) out.push('errors', 'dead-letters', 'events');
  return out;
}

function keyFor(list: HomeList, vhost: string): readonly unknown[] {
  switch (list) {
    case 'flows': return homeWorkflowsQuery(vhost).queryKey;
    case 'errors': return ['workflow-errors', vhost];
    case 'dead-letters': return ['dead-letters', 'stats', vhost];
    case 'events': return ['logs', 'recent', vhost];
  }
}

/** Refetches the lists on Home that the latest frame says changed. */
export function useHomeLiveRefresh(vhost: string, stats: DashboardStats) {
  const qc = useQueryClient();
  const last = useRef<{ vhost: string; stats: DashboardStats } | null>(null);
  useEffect(() => {
    // The placeholder shown before the first frame is not a reading: the
    // first real frame is compared with nothing.
    if (stats === EMPTY_STATS) return;
    const prev = last.current?.vhost === vhost ? last.current.stats : null;
    last.current = { vhost, stats };
    for (const list of changedOnHome(prev, stats)) {
      void qc.invalidateQueries({ queryKey: keyFor(list, vhost) });
    }
  }, [qc, vhost, stats]);
}
