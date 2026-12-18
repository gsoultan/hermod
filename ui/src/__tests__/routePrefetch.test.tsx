import { QueryClient } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { beforeEach, describe, expect, it } from 'vitest'
import { createAppRouter } from '../router'
import { server, signInAs } from '@/test/setupTests'

/**
 * Pointing at a link preloaded nothing: every page was a React.lazy the router
 * could not see, and no route had a loader, so each navigation was "download
 * the page's code, render it, then ask for its data", one after the other.
 * Preloading a route now starts both.
 */
describe('route preload', () => {
  let asked: string[]
  beforeEach(() => {
    asked = []
    signInAs('Administrator')
    server.use(
      http.get('/api/config/status', () => HttpResponse.json({ configured: true, user_setup: true })),
      http.get('/api/workflows/:id', ({ params }) => {
        asked.push(`workflow ${params.id}`)
        return HttpResponse.json({ id: params.id, name: 'Orders', nodes: [], edges: [] })
      }),
      http.get('/api/workflows', ({ request }) => {
        asked.push(`list ${new URL(request.url).search}`)
        return HttpResponse.json({ data: [], total: 0 })
      }),
    )
  })

  it("fetches a flow's data when a link to it is preloaded, into the cache its page reads", async () => {
    const qc = new QueryClient()
    const router = createAppRouter(qc)
    await router.preloadRoute({ to: '/workflows/$id', params: { id: 'w1' } })

    await expect.poll(() => qc.getQueryData(['workflow', 'w1'])).toMatchObject({ name: 'Orders' })
    expect(asked).toEqual(['workflow w1'])
  })

  it('fetches the first page of Flows when its link is preloaded', async () => {
    const qc = new QueryClient()
    const router = createAppRouter(qc)
    await router.preloadRoute({ to: '/workflows' })

    await expect.poll(() => qc.getQueryData(['workflows', 1, '', 'all', 'all'])).toEqual({ data: [], total: 0 })
  })

  it('asks once when the same link is preloaded again while its data is fresh', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { staleTime: 5_000 } } })
    const router = createAppRouter(qc)
    await router.preloadRoute({ to: '/workflows/$id', params: { id: 'w2' } })
    await expect.poll(() => qc.getQueryData(['workflow', 'w2'])).toBeTruthy()
    await router.preloadRoute({ to: '/workflows/$id', params: { id: 'w2' } })
    expect(asked.filter((a) => a === 'workflow w2')).toHaveLength(1)
  })
})
