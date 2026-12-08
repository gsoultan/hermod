import { render, screen, waitFor, fireEvent, within } from '@testing-library/react'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { describe, expect, it, vi } from 'vitest'
import { VHostProvider } from '@/context/VHostContext'
import { ConfirmProvider } from '@/components/common/ConfirmProvider'
import { server, signInAs } from '../test/setupTests'
import WorkflowsPage from '../pages/workflows/WorkflowsPage'
import { canEditRole, canOperateFlows, ROLES } from '@/auth/roles'

vi.mock('@tanstack/react-router', () => ({
  Link: (props: any) => <button {...props} />,
  useNavigate: () => () => {},
}))

// The roles are a ladder. An Operator reads what a Viewer reads and may also
// turn flows on and off. A check written as "is this a Viewer?" handed an
// Operator every Editor button, so each one asks what the role may do.
describe('roles', () => {
  it('lets only an Editor or Administrator edit', () => {
    expect(ROLES.filter(canEditRole)).toEqual(['Administrator', 'Editor'])
  })
  it('lets an Operator, an Editor and an Administrator turn flows on and off', () => {
    expect(ROLES.filter(canOperateFlows)).toEqual(['Administrator', 'Editor', 'Operator'])
  })
  it('gives a role it does not know nothing', () => {
    for (const role of [null, undefined, '', 'operator']) {
      expect(canEditRole(role)).toBe(false)
      expect(canOperateFlows(role)).toBe(false)
    }
  })
})

describe('Flows list as an Operator', () => {
  it('has the on/off switch, and a selection offers on and off only', async () => {
    signInAs('Operator')
    let active = false
    server.use(
      http.get('/api/workers', () => HttpResponse.json({ data: [] })),
      http.get('/api/workflows', () =>
        HttpResponse.json({ data: [{ id: 'wf1', name: 'Orders', vhost: 'default', worker_id: '', active, status: '', nodes: [], edges: [] }], total: 1 }),
      ),
      http.post('/api/workflows/wf1/toggle', () => { active = !active; return HttpResponse.json({ ok: true }) }),
    )

    render(
      <MantineProvider>
        <ConfirmProvider>
          <QueryClientProvider client={new QueryClient()}>
            <VHostProvider>
              <WorkflowsPage />
            </VHostProvider>
          </QueryClientProvider>
        </ConfirmProvider>
      </MantineProvider>,
    )

    await screen.findByRole('table', { name: 'Flows' })
    const row = screen.getAllByRole('row')[1]
    fireEvent.click(within(row).getByRole('switch', { name: 'Turn on Orders' }))
    await waitFor(() => expect(within(row).getByText('On')).toBeInTheDocument())

    // Nothing that changes the flow itself.
    expect(screen.queryByRole('button', { name: 'New flow' })).not.toBeInTheDocument()
    expect(within(row).queryByRole('button', { name: 'More for Orders' })).not.toBeInTheDocument()

    fireEvent.click(within(row).getByRole('checkbox', { name: 'Select Orders' }))
    const bar = await screen.findByRole('region', { name: '1 selected' })
    expect(within(bar).getByRole('button', { name: 'Turn on' })).toBeInTheDocument()
    expect(within(bar).getByRole('button', { name: 'Turn off' })).toBeInTheDocument()
    for (const name of ['Move to workspace', 'Export JSON', 'Delete']) {
      expect(within(bar).queryByRole('button', { name })).not.toBeInTheDocument()
    }
  })
})
