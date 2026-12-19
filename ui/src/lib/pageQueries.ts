import { queryOptions } from '@tanstack/react-query'
import { apiFetch } from '@/api'
import { API_BASE } from '@/constants'
import type { Workflow } from '@/types'

/**
 * The main query of each page that the router prefetches on hover, shared by
 * the page and its route so both name the same cache entry. A prefetch under
 * any other key or function would fetch data the page then fetches again.
 *
 * Only a page's main read is here, never its polling panels: a hover should
 * cost at most one request, and only for data the page shows first.
 */

/** The vhost the UI is showing, as VHostProvider reads it on start. */
export function selectedVHostNow(): string {
  try {
    return localStorage.getItem('hermod_selected_vhost') || 'all'
  } catch {
    return 'all'
  }
}

/** One flow, as its page and its editor read it. */
export const workflowQuery = (id: string) => queryOptions({
  queryKey: ['workflow', id],
  queryFn: async ({ signal }) => {
    const res = await apiFetch(`${API_BASE}/workflows/${id}`, { signal })
    if (!res.ok) throw new Error('Failed to fetch workflow')
    return (await res.json()) as Workflow
  },
})

/** The flows on the home page. */
export const homeWorkflowsQuery = (vhost: string) => queryOptions({
  queryKey: ['workflows', 'home', vhost],
  queryFn: async ({ signal }) => {
    const res = await apiFetch(`/api/workflows?limit=100&vhost=${encodeURIComponent(vhost)}`, { silent: true, signal })
    return (await res.json()) as { data: Workflow[]; total: number }
  },
})

/** Rows per page on the Flows page. */
export const WORKFLOWS_PER_PAGE = 30

/** A page of the Flows list. */
export const workflowsListQuery = (page: number, search: string, vhost: string, workspace: string) => queryOptions({
  queryKey: ['workflows', page, search, vhost, workspace],
  queryFn: async ({ signal }): Promise<{ data: Workflow[], total: number }> => {
    let url = `${API_BASE}/workflows?page=${page}&limit=${WORKFLOWS_PER_PAGE}&search=${encodeURIComponent(search)}&vhost=${vhost}`
    if (workspace !== 'all') {
      url += `&workspace_id=${workspace}`
    }
    const res = await apiFetch(url, { signal })
    return res.json()
  },
})
