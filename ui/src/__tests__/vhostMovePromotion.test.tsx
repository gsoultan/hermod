import { render, screen } from '@testing-library/react'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { describe, expect, it } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import { VHostMovePromotion } from '@/pages/workflows/WorkflowEditor/components/VHostMovePromotion'

// Moving a flow to another vhost said nothing about promotion: the route
// belongs to the vhost, so the flow silently stopped promoting anywhere, and
// a copy already on production stayed in the old vhost there, where a send
// from the new vhost is refused. Both now show before the save.

const link = (over: Record<string, unknown>) => ({
  id: 'l-1', name: 'Production', url: 'https://prod', role: 'production', created_by: 'root', created_at: '',
  reachable: true, vhost: 'Academic', target_vhost: 'Academic', ...over,
})

const sent = (over: Record<string, unknown> = {}) => ({
  id: 'p1', peer_id: 'l-1', from_env: 'Production', workflow_id: 'wf1', workflow_name: 'Training', vhost: 'Academic',
  from_version: 3, sender: 'ada', start: true, auto_rollback: true, status: 'deployed', created_at: '2026-12-01T09:00:00Z', ...over,
})

function show(links: unknown[], log: unknown[] = []) {
  server.use(
    http.get('/api/environments/links', () => HttpResponse.json(links)),
    http.get('/api/environments/sent', () => HttpResponse.json(log)),
    http.get('/api/vhosts', () => HttpResponse.json({ data: [{ name: 'Academic' }, { name: 'Osiris' }] })),
  )
  return render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <VHostMovePromotion workflowId="wf1" savedVHost="Academic" vhost="Osiris" />
      </QueryClientProvider>
    </MantineProvider>,
  )
}

describe('promotion, when a flow moves to another vhost', () => {
  it('says the new vhost promotes nowhere, and lets an administrator connect it', async () => {
    signInAs('Administrator', 'root')
    show([link({})])
    expect(await screen.findByText('Stops here')).toBeInTheDocument()
    expect(screen.getByText(/Academic promotes to Production › Academic\. Osiris doesn't promote anywhere yet/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Connect Osiris to Production' })).toBeInTheDocument()
    expect(screen.queryByText(/Already on Production/)).not.toBeInTheDocument()
  })

  it('tells anyone else that an administrator connects it', async () => {
    signInAs('Editor', 'ada')
    show([link({})])
    expect(await screen.findByText(/After you save, Promote lets you ask an administrator/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Connect Osiris/ })).not.toBeInTheDocument()
  })

  it('warns when the flow is already on production in the old vhost', async () => {
    signInAs('Administrator', 'root')
    show([link({})], [sent()])
    expect(await screen.findByText(/Already on Production, in Academic\./)).toBeInTheDocument()
    expect(screen.getByText(/will refuse a send from Osiris until that copy is in Osiris on Production too/)).toBeInTheDocument()
  })

  it('names where the new vhost promotes when it has a route', async () => {
    signInAs('Administrator', 'root')
    show([link({}), link({ id: 'l-2', vhost: 'Osiris', target_vhost: 'Osiris' })])
    expect(await screen.findByText(/Osiris promotes to Production › Osiris\./)).toBeInTheDocument()
    expect(screen.getByText('Promotes')).toBeInTheDocument()
  })

  it('says nothing when neither vhost promotes anywhere', async () => {
    signInAs('Administrator', 'root')
    show([], [])
    await new Promise((r) => setTimeout(r, 50))
    expect(screen.queryByTestId('vhost-move-promotion')).not.toBeInTheDocument()
  })
})
