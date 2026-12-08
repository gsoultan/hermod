import type { Tone } from '@/components/rows';

/**
 * What a connection row says, as plain functions: the state from the live
 * feed and the saved record, and the one line of detail under the name.
 */

export type ConnectionKind = 'source' | 'sink';

interface Saved { active?: boolean; status?: string; type: string; vhost?: string; worker_id?: string; workspace_id?: string }

/**
 * The live feed reports per workflow. A source is named by source_id; a sink
 * is named by sink_id, or listed under sink_statuses when a workflow writes
 * to several. The worst word wins, so one failing workflow shows.
 */
export function liveStatusFor(liveStatuses: Record<string, any>, kind: ConnectionKind, id: string): string | null {
  const found: string[] = [];
  for (const s of Object.values(liveStatuses || {})) {
    if (!s) continue;
    if (s[`${kind}_id`] === id && s[`${kind}_status`]) found.push(s[`${kind}_status`]);
    const many = s[`${kind}_statuses`];
    if (many && many[id]) found.push(many[id]);
  }
  if (found.length === 0) return null;
  for (const word of ['error', 'reconnecting', 'connecting', 'running']) {
    if (found.some((f) => f === word)) return word;
  }
  return found[0];
}

export function connectionState(saved: Saved, live: string | null): { tone: Tone; label: string } {
  const status = live || saved.status;
  if (!saved.active && !live && !saved.status) return { tone: 'off', label: 'Offline' };
  if (status === 'running') return { tone: 'ok', label: 'Online' };
  if (status === 'error' || (status && status.startsWith('error'))) return { tone: 'err', label: 'Offline' };
  if (status === 'reconnecting') return { tone: 'warn', label: 'Reconnecting' };
  if (status === 'connecting') return { tone: 'warn', label: 'Connecting' };
  return { tone: 'ok', label: status ? status.charAt(0).toUpperCase() + status.slice(1) : 'Online' };
}

/** "postgresql · prod · worker-eu · Sales ops": what it is, where it lives, who runs it. */
export function connectionDetail(saved: Saved, workerName?: string | null, workspaceName?: string | null): string {
  return [saved.type, saved.vhost || 'default', workerName, workspaceName].filter(Boolean).join(' · ');
}

/** Host and port of a URL-like string, never its user, password, path or query. */
function hostOf(raw: string): string | null {
  const s = raw.trim();
  // Go's MySQL DSN: user:pass@tcp(host:port)/db
  const tcp = /@[a-z]+\(([^)]+)\)/i.exec(s);
  if (tcp) return tcp[1];
  try {
    const u = new URL(s.includes('://') ? s : `x://${s}`);
    return u.host || null;
  } catch {
    // key=value DSN: host=db port=5432 password=...
    const host = /(?:^|\s)host=([^\s]+)/.exec(s)?.[1];
    const port = /(?:^|\s)port=(\d+)/.exec(s)?.[1];
    return host ? (port ? `${host}:${port}` : host) : null;
  }
}

/**
 * Where a connection points, in one short line for a list: host and port, a
 * URL's host, brokers, a bucket, or the agent it runs through. Read from the
 * config without ever showing a credential: a connection string's password
 * stays out, so does a URL's user, path and query.
 */
export function connectionAddress(saved: { type: string; config?: Record<string, any> }, agentName?: string | null): string {
  const c = saved.config ?? {};
  if (agentName) return `agent · ${agentName}`;
  if (c.host) return c.port ? `${c.host}:${c.port}` : String(c.host);
  for (const key of ['connection_string', 'dsn', 'uri', 'url', 'endpoint', 'addr', 'address']) {
    if (typeof c[key] === 'string' && c[key]) {
      const host = hostOf(c[key]);
      if (host) return host;
    }
  }
  if (c.brokers) {
    const list = Array.isArray(c.brokers) ? c.brokers : String(c.brokers).split(',');
    return list.map((b: string) => b.trim()).filter(Boolean).join(', ');
  }
  if (c.bucket) return `s3://${c.bucket}`;
  if (typeof c.path === 'string' && c.path) return c.path;
  return '—';
}
