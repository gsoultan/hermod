import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import { VHostMovePlan } from '@/pages/workflows/WorkflowEditor/components/VHostMovePlan'
import { outcome, savedVHostOf, type MovePlan } from '@/lib/vhostMove'

// Changing a flow's vhost used to move only the flow: its connections stayed
// behind and nothing said so. The drawer now shows, before the save, what each
// connection will do.

const plan: MovePlan = {
  from: 'Academic', to: 'Register',
  items: [
    { kind: 'sink', id: 'mysql', name: 'Registrar MySQL', type: 'mysql', action: 'use_existing', reason: 'same_connection', node_ids: ['n3'], target: { id: 'reg', name: 'Registrar DB' }, delete_old: true },
    { kind: 'sink', id: 'kafka', name: 'Audit Kafka', type: 'kafka', action: 'copy', reason: 'used_elsewhere', node_ids: ['n4'], used_by: [{ id: 'c', name: 'Course catalog', vhost: 'Academic' }] },
    { kind: 'source', id: 'api', name: 'Students API', type: 'http', action: 'move', reason: 'unused', node_ids: ['n2'] },
    { kind: 'source', id: 'cdc', name: 'Academic Postgres', type: 'postgres', action: 'keep', reason: 'position_bound', node_ids: ['n1', 'n5'], used_by: [{ id: 'g', name: 'Grades export', vhost: 'Academic' }] },
  ],
  subflows: [{ node_id: 'n6', subflow_id: 'norm', name: 'Normalise address', vhost: 'Academic' }],
  problems: [{ kind: 'step_secret', message: 'step mask reads [secret EMAIL_SALT], which vhost "Register" does not have' }],
}

let asked: any = null

function renderPlan(onKeep = () => {}) {
  return render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <VHostMovePlan workflowId="wf1" savedVHost="Academic" vhost="Register" onKeep={onKeep} nodes={[
          { id: 'n1', type: 'source', ref_id: 'cdc', label: 'Academic Postgres' },
          { id: 'n5', type: 'transformation', config: { sourceId: 'cdc' }, label: 'Look up student' },
          { id: 'n6', type: 'subflow', config: { subflow_id: 'norm' }, label: 'Call: Normalise address' },
          { id: 'mask', type: 'transformation', config: { salt: '{{secret.EMAIL_SALT}}' }, label: 'Mask email' },
        ]} />
      </QueryClientProvider>
    </MantineProvider>,
  )
}

beforeEach(() => {
  asked = null
  signInAs('Editor')
  server.use(http.post('/api/workflows/:id/vhost-move', async ({ request }) => {
    asked = await request.json()
    return HttpResponse.json(plan)
  }))
})

describe('the move plan in Flow settings', () => {
  it('asks the server about the unsaved steps and names what happens to each connection', async () => {
    renderPlan()
    expect(await screen.findByText('Registrar MySQL')).toBeInTheDocument()
    expect(asked.vhost).toBe('Register')
    expect(asked.nodes.map((n: any) => n.id)).toEqual(['n1', 'n5', 'n6', 'mask'])

    expect(screen.getByText("Uses Register's")).toBeInTheDocument()
    expect(screen.getByText(/Register has Registrar DB with the same settings\. Nothing else uses this one, so it is deleted\./)).toBeInTheDocument()
    expect(screen.getByText('Copied')).toBeInTheDocument()
    expect(screen.getByText(/Also used by Course catalog/)).toBeInTheDocument()
    expect(screen.getByText('Moves')).toBeInTheDocument()
    expect(screen.getByText('Stays shared')).toBeInTheDocument()
    expect(screen.getByText(/stays in Academic/)).toBeInTheDocument()
  })

  it('lists the steps that point at a connection, and the sub-flow that stays', async () => {
    renderPlan()
    expect(await screen.findByText('Look up student')).toBeInTheDocument()
    expect(screen.getByText(/Its database Academic Postgres: stays shared/)).toBeInTheDocument()
    expect(screen.getByText('Sub-flow stays')).toBeInTheDocument()
    expect(screen.getByText(/Calls Normalise address in Academic/)).toBeInTheDocument()
  })

  it('shows what refuses the save, with the way to fix it', async () => {
    renderPlan()
    const alert = await screen.findByRole('alert')
    expect(within(alert).getByText(/EMAIL_SALT/)).toBeInTheDocument()
    // The server names a step by its id, which the person never sees.
    expect(within(alert).getByText(/^Mask email reads/)).toBeInTheDocument()
    expect(within(alert).getByRole('link', { name: "Open Register's secrets" })).toHaveAttribute('href', '/developer?tab=secrets')
  })

  it('puts the vhost back', async () => {
    const onKeep = vi.fn()
    renderPlan(onKeep)
    await userEvent.click(await screen.findByRole('button', { name: 'Keep it in Academic' }))
    expect(onKeep).toHaveBeenCalled()
  })
})

describe('the words', () => {
  it('reports the outcome after the save', () => {
    expect(outcome({ ...plan.items[0], deleted: true }, plan)).toBe("Registrar MySQL → now uses Register's Registrar DB. The old one was deleted.")
    expect(outcome({ ...plan.items[1], new_name: 'Audit Kafka (Register)' }, plan)).toBe('Audit Kafka → copied into Register as Audit Kafka (Register)')
    expect(outcome(plan.items[3], plan)).toBe('Academic Postgres → stays in Academic, shared')
  })

  it('reads the saved vhost from the editor baseline', () => {
    expect(savedVHostOf(JSON.stringify({ settings: { vhost: 'Academic' } }))).toBe('Academic')
    expect(savedVHostOf(JSON.stringify({ settings: { vhost: '' } }))).toBe('default')
    expect(savedVHostOf(null)).toBeNull()
    expect(savedVHostOf('not json')).toBeNull()
  })
})
