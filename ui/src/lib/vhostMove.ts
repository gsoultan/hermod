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
  secrets?: MoveSecret[];
}

/**
 * What the save does to one secret the moving parts read. Values never reach
 * the browser: only names and what happens to them.
 */
export type SecretAction = 'copy' | 'exists' | 'differs' | 'global' | 'missing';

export interface MoveSecret {
  name: string;
  action: SecretAction;
  /** The steps and connections of the move that read it. */
  read_by?: string[];
  /** What still reads it in the old vhost after the move. */
  used_by?: string[];
  /** The old vhost's copy is removed after the save. */
  remove_old?: boolean;
  kept?: boolean;
  copied?: boolean;
  removed?: boolean;
  note?: string;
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

/** Problems first, then what changes, then what is already fine. */
const secretRank: Record<SecretAction, number> = { missing: 0, differs: 1, copy: 2, exists: 3, global: 4 };

export function sortedSecrets(secrets: MoveSecret[] = []): MoveSecret[] {
  return [...secrets].sort((a, b) => (secretRank[a.action] ?? 9) - (secretRank[b.action] ?? 9));
}

/** The badge on a secret's row. A copy whose old one goes is a move. */
export function secretLabel(s: MoveSecret, to: string): string {
  switch (s.action) {
    case 'missing': return 'Needs a value';
    case 'differs': return `${to}'s value differs`;
    case 'copy': return s.remove_old ? 'Moves' : 'Copied';
    case 'exists': return `Already in ${to}`;
    default: return 'Global';
  }
}

export function secretColor(s: MoveSecret): string {
  switch (s.action) {
    case 'missing': return 'red';
    case 'differs': return 'orange';
    case 'copy': return s.remove_old ? 'blue' : 'violet';
    case 'exists': return 'green';
    default: return 'gray';
  }
}

function names(list: string[] = []): string {
  if (list.length === 0) return 'something else';
  return list.length === 1 ? list[0] : `${list[0]} and ${list.length - 1} more`;
}

/** The line under a secret in the plan, before the save. */
export function secretReason(s: MoveSecret, plan: Pick<MovePlan, 'from' | 'to'>): string {
  const old = s.remove_old
    ? `${plan.from}'s is removed, since nothing there reads it.`
    : s.used_by?.length ? `${plan.from} keeps its own for ${names(s.used_by)}.` : '';
  switch (s.action) {
    case 'missing':
      return `Nothing to copy from ${plan.from}. Saving waits for a value.`;
    case 'differs':
      return `${plan.to} already has it with a different value. It is left as it is, so this flow uses ${plan.to}'s from now on. ${old}`.trim();
    case 'copy':
      return s.remove_old
        ? `Copied to ${plan.to}. Nothing left in ${plan.from} reads it, so it is removed there.`
        : `Copied to ${plan.to}. ${plan.from} keeps it for ${names(s.used_by)}.`;
    case 'exists':
      return `${plan.to} has the same one. ${old}`.trim();
    default:
      return 'Shared by every vhost.';
  }
}

/** The short count pills over the secrets list. */
export function secretCounts(secrets: MoveSecret[] = []): string[] {
  const count = (f: (s: MoveSecret) => boolean) => secrets.filter(f).length;
  return [
    [count((s) => s.action === 'missing'), 'needs a value'],
    [count((s) => s.action === 'copy' && !!s.remove_old), 'moves'],
    [count((s) => s.action === 'copy' && !s.remove_old), 'copied'],
    [count((s) => s.action === 'exists'), 'already there'],
    [count((s) => s.action === 'differs'), 'differs'],
  ].filter(([n]) => (n as number) > 0).map(([n, w]) => `${n} ${w}`);
}

/** The lines about the secrets after the save, one per outcome. */
export function secretOutcomes(plan: MovePlan): string[] {
  const all = (plan.secrets ?? []).filter((s) => s.action !== 'global');
  const list = (f: (s: MoveSecret) => boolean) => all.filter(f).map((s) => s.name).join(', ');
  // An old copy that was due to go but stayed: ticked to keep, or kept for a
  // reason the save found (said in brackets).
  const stayed = all.filter((s) => s.remove_old && !s.removed && (s.kept || s.note))
    .map((s) => (s.note && !s.kept ? `${s.name} (${s.note})` : s.name)).join(', ');
  return [
    [`Moved to ${plan.to}`, list((s) => !!s.copied && !!s.removed)],
    [`Copied to ${plan.to}`, list((s) => !!s.copied && !s.removed)],
    [`Already in ${plan.to}`, list((s) => s.action === 'exists' || s.action === 'differs')],
    [`Removed from ${plan.from}`, list((s) => !s.copied && !!s.removed)],
    [`Kept in ${plan.from}`, stayed],
  ].filter(([, v]) => v !== '').map(([k, v]) => `${k}: ${v}`);
}

/** The query that tells the save which old copies to keep. */
export function keepSecretsQuery(keep: string[]): string {
  return keep.length ? `?keep_secrets=${encodeURIComponent(keep.join(','))}` : '';
}

/** The plan in an error the save threw, when what refused it is a list of problems. */
export function refusedMove(err: unknown): MovePlan | null {
  const plan = (err as { data?: { vhost_move?: MovePlan } } | null)?.data?.vhost_move;
  return plan && (plan.problems?.length ?? 0) > 0 ? plan : null;
}

