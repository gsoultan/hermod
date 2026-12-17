import { renderHook, waitFor, act } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { http, HttpResponse } from 'msw'
import { vi } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import { useWorkflowStore } from '@/pages/workflows/WorkflowEditor/store/useWorkflowStore'
import { useWorkflowMutations } from '@/pages/workflows/WorkflowEditor/hooks/useWorkflowMutations'

const navigate = vi.fn()
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => navigate }))

/**
 * Submitting the first source of a new workflow saves the workflow behind the
 * scenes, which creates it. That save used to take the same path as the
 * toolbar's Save and open the workflow list, so the operator was thrown out of
 * the editor halfway through building the flow. It must instead reopen the
 * editor on the workflow it just created, in place of /workflows/new, so the
 * next save updates that workflow rather than creating another.
 */
function mountNew() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return renderHook(() => useWorkflowMutations('new', true, [], () => {}), {
    wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
  }).result
}

describe('submitting a node in a new workflow', () => {
  beforeEach(() => {
    signInAs('Editor')
    navigate.mockReset()
    useWorkflowStore.setState({
      name: 'Orders',
      nodes: [{ id: 'src-1', type: 'source', position: { x: 0, y: 0 }, data: { label: 'Source' } }] as any,
      edges: [],
      persistedBaseline: 'blank',
      selectedNode: { id: 'src-1', type: 'source', position: { x: 0, y: 0 }, data: { label: 'Source' } } as any,
    })
    server.use(http.post('/api/workflows', () => HttpResponse.json({ id: 'wf-1' }, { status: 201 })))
  })

  it('keeps the editor open on the workflow it created', async () => {
    const result = mountNew()
    act(() => result.current.handleInlineSave({ id: 'pg-1', name: 'Orders DB' } as any))
    await waitFor(() =>
      expect(navigate).toHaveBeenCalledWith({ to: '/workflows/$id/edit', params: { id: 'wf-1' }, replace: true }),
    )
    expect(navigate).not.toHaveBeenCalledWith({ to: '/workflows' })
  })
})
