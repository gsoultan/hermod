import { createContext, useContext } from 'react'
import { useQuery } from '@tanstack/react-query'
import { apiFetch } from '@/api'
import { isSecretVHost } from '@/lib/vhostSecrets'

/** One saved AI connection (pkg/llm/connections Connection). */
export interface AIConnection {
  name: string
  provider: string
  model?: string
  base_url?: string
  /** Always a {{secret.NAME}} reference; the server refuses a plain key. */
  api_key?: string
  access_key_id?: string
  region?: string
  project?: string
  auth_header?: string
  json_mode?: string
  max_concurrency?: number
  /** Where an administrator says the provider handles data. */
  declared_location?: string
  updated_by?: string
  updated_at?: string
}

/** A connection with what the vhost's rule makes of it and who uses it. */
export interface AIConnectionEntry extends AIConnection {
  /** "self-hosted", a region, a group such as eu-*, or "" when unknown. */
  place: string
  allowed: boolean
  used_by: { id: string; name: string }[]
}

/** Where a vhost may send data for AI (pkg/llm/connections Policy). */
export interface AIResidency {
  restricted: boolean
  regions?: string[]
}

/** GET /api/vhosts/{vhost}/ai/connections. */
export interface AIConnectionsReport {
  vhost: string
  residency: AIResidency
  connections: AIConnectionEntry[]
}

/** How a test went. A provider that refused answers ok false, not a failed request. */
export interface AIConnectionTest {
  ok: boolean
  model?: string
  latency_ms: number
  error?: string
}

/** connections.ValidName: workflows refer to a connection by this name. */
export const AI_CONNECTION_NAME_PATTERN = /^[A-Za-z0-9](?:[A-Za-z0-9 _.-]{0,62}[A-Za-z0-9_.-])?$/

export const aiConnectionNameRule = 'Up to 64 letters, digits, spaces, dots, dashes and underscores.'

/** connections.placePattern: a region, or a group of them ending in -*. */
export const AI_PLACE_PATTERN = /^[a-z0-9]+(-[a-z0-9]+)*(-\*)?$/

export const SELF_HOSTED = 'self-hosted'

export function placeLabel(place: string): string {
  if (place === SELF_HOSTED) return 'Self-hosted'
  return place || 'Unknown'
}

export function residencyLabel(r: AIResidency): string {
  if (!r.restricted) return 'any AI provider'
  if (!r.regions?.length) return 'self-hosted AI servers only'
  return `self-hosted AI servers, and providers in ${r.regions.join(', ')}`
}

/** Whether the rule lets data go to a place (Policy.Allows): a group of regions needs an entry that covers all of it. */
export function residencyAllows(r: AIResidency, place: string): boolean {
  if (!r.restricted || place === SELF_HOSTED) return true
  if (!place) return false
  return (r.regions ?? []).some((entry) => entry === place || (entry.endsWith('*') && `${place}-`.startsWith(entry.slice(0, -1))))
}

export const aiConnectionsKey = (vhost: string) => ['ai-connections', vhost] as const

const baseUrl = (vhost: string) => `/api/vhosts/${encodeURIComponent(vhost)}/ai`

async function send<T>(url: string, method: string, body?: unknown): Promise<T> {
  // silent: the caller shows a refusal where it happened.
  const res = await apiFetch(url, {
    method,
    silent: true,
    ...(body === undefined ? {} : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
  })
  return (await res.json()) as T
}

export async function getAIConnections(vhost: string, signal?: AbortSignal): Promise<AIConnectionsReport> {
  const res = await apiFetch(`${baseUrl(vhost)}/connections`, { signal, silent: true })
  return (await res.json()) as AIConnectionsReport
}

export const saveAIConnection = (vhost: string, c: AIConnection) =>
  send<AIConnectionsReport>(`${baseUrl(vhost)}/connections/${encodeURIComponent(c.name)}`, 'PUT', c)

export const deleteAIConnection = (vhost: string, name: string) =>
  send<AIConnectionsReport>(`${baseUrl(vhost)}/connections/${encodeURIComponent(name)}`, 'DELETE')

export const testAIConnection = (vhost: string, c: AIConnection) =>
  send<AIConnectionTest>(`${baseUrl(vhost)}/connections/test`, 'POST', c)

export const saveAIResidency = (vhost: string, r: AIResidency) =>
  send<AIConnectionsReport>(`${baseUrl(vhost)}/residency`, 'PUT', r)

/** The fields the server takes back: an entry without what it worked out. */
export function connectionOf({ place: _place, allowed: _allowed, used_by: _usedBy, ...c }: AIConnectionEntry): AIConnection {
  return c
}

/**
 * The saved AI connections of the workflow being edited: its vhost's. Null
 * until they are read, and when they cannot be (an older server, a storage
 * without them), so a form never calls a connection missing on a guess.
 */
export const AIConnectionsContext = createContext<AIConnectionsReport | null>(null)

/** A vhost's saved connections for an editor's picker, or null. */
export function useAIConnections(vhost: string | undefined, enabled = true): AIConnectionsReport | null {
  const { data } = useQuery({
    queryKey: aiConnectionsKey(vhost ?? ''),
    queryFn: ({ signal }) => getAIConnections(vhost as string, signal),
    enabled: enabled && isSecretVHost(vhost),
    retry: false,
    staleTime: 30_000,
  })
  return data ?? null
}

/** The provider an AI step ends up calling: its saved connection's, or its own. */
export function useStepProvider(config: { connection?: unknown; provider?: unknown }): string | undefined {
  const saved = useContext(AIConnectionsContext)
  if (typeof config.connection === 'string' && config.connection) {
    return saved?.connections.find((c) => c.name === config.connection)?.provider
  }
  return typeof config.provider === 'string' && config.provider ? config.provider : undefined
}
