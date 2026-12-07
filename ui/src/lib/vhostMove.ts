import { apiFetch } from '@/api';

/**
 * What saving a flow under another virtual host does to the connections it
 * uses from the vhost it leaves. Decided by the server (package vhostmove);
 * this file only words it.
 */
export type MoveAction = 'use_existing' | 'copy' | 'move' | 'keep';

export interface MoveRef { id: string; name?: string; vhost?: string }

export interface MoveItem {
  kind: 'source' | 'sink';
  id: string;
  name: string;
  type: string;
  action: MoveAction;
  reason: 'same_connection' | 'used_elsewhere' | 'unused' | 'position_bound' | 'linked' | string;
  node_ids?: string[];
  used_by?: MoveRef[];
  target?: MoveRef;
  delete_old?: boolean;
  new_id?: string;
  new_name?: string;
  deleted?: boolean;
  note?: string;
}

export interface SubflowCall { node_id: string; subflow_id: string; name?: string; vhost?: string }

export interface MoveProblem { kind: string; subject?: string; message: string }

export interface MovePlan {
  from: string;
  to: string;
  items: MoveItem[];
  subflows?: SubflowCall[];
  problems?: MoveProblem[];
}

export async function planVHostMove(workflowId: string, vhost: string, nodes: unknown[], signal?: AbortSignal): Promise<MovePlan> {
  const res = await apiFetch(`/api/workflows/${encodeURIComponent(workflowId)}/vhost-move`, {
    method: 'POST',
    body: JSON.stringify({ vhost, nodes }),
    signal,
    silent: true,
  });
  return res.json();
}

/** The pill on a connection's row. */
export function actionLabel(item: MoveItem, to: string): string {
  switch (item.action) {
    case 'use_existing': return `Uses ${to}'s`;
    case 'copy': return 'Copied';
    case 'move': return 'Moves';
    default: return 'Stays shared';
  }
}

export function actionColor(action: MoveAction): string {
  return { use_existing: 'green', copy: 'violet', move: 'blue', keep: 'orange' }[action] ?? 'gray';
}

/** "Course catalog", "Course catalog and 2 more", "a flow in hr". */
function users(list: MoveRef[] = []): string {
  if (list.length === 0) return 'another flow';
  const first = list[0].name || `a flow in ${list[0].vhost}`;
  return list.length === 1 ? first : `${first} and ${list.length - 1} more`;
}

/** The line under a connection in the plan, before the save. */
export function planReason(item: MoveItem, plan: Pick<MovePlan, 'from' | 'to'>): string {
  switch (item.action) {
    case 'use_existing':
      return `${plan.to} has ${item.target?.name || 'the same connection'} with the same settings. ` +
        (item.delete_old ? 'Nothing else uses this one, so it is deleted.' : `This one stays for ${users(item.used_by)}.`);
    case 'copy':
      return `Also used by ${users(item.used_by)}, which keeps the original.`;
    case 'move':
      return item.reason === 'linked' || (item.node_ids?.length ?? 0) === 0
        ? 'Linked to another connection of this flow, and moves with it.'
        : 'No other flow uses it.';
    default:
      return item.reason === 'linked'
        ? `Linked to a connection ${users(item.used_by)} also uses, so the set stays in ${plan.from}.`
        : `Its change stream is also read by ${users(item.used_by)}. A copy would need a new position, so it stays in ${plan.from}.`;
  }
}

/** The line about a connection after the save. */
export function outcome(item: MoveItem, plan: Pick<MovePlan, 'from' | 'to'>): string {
  switch (item.action) {
    case 'use_existing':
      return `${item.name} → now uses ${plan.to}'s ${item.target?.name ?? ''}.` +
        (item.deleted ? ' The old one was deleted.' : item.note ? ` ${item.note}` : '');
    case 'copy':
      return `${item.name} → copied into ${plan.to}${item.new_name ? ` as ${item.new_name}` : ''}`;
    case 'move':
      return `${item.name} → moved`;
    default:
      return `${item.name} → stays in ${plan.from}, shared`;
  }
}

/** The vhost the editor last loaded or saved, from its baseline snapshot. */
export function savedVHostOf(baseline: string | null | undefined): string | null {
  if (!baseline) return null;
  try {
    const v = JSON.parse(baseline)?.settings?.vhost;
    return typeof v === 'string' && v !== '' ? v : 'default';
  } catch {
    return null;
  }
}

/** One count on a Connections row, across every vhost. */
export interface UsageCount { total: number; other_vhosts: number }

export interface ForeignConnection { kind: 'source' | 'sink'; id: string; name?: string; type?: string; vhost: string; used_here: number }

export interface ConnectionUsage {
  sources: Record<string, UsageCount>;
  sinks: Record<string, UsageCount>;
  foreign: ForeignConnection[];
}

export async function connectionUsage(vhost: string): Promise<ConnectionUsage> {
  const q = vhost && vhost !== 'all' ? `?vhost=${encodeURIComponent(vhost)}` : '';
  const res = await apiFetch(`/api/connections/usage${q}`, { silent: true });
  return res.json();
}
