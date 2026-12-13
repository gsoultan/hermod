import { describe, it, expect, beforeEach } from 'vitest'
import { renderHook } from '@testing-library/react'
import type { Node, Edge } from '@xyflow/react'
import { useNodeContext } from '@/pages/workflows/WorkflowEditor/hooks/useNodeContext'
import { useWorkflowStore } from '@/pages/workflows/WorkflowEditor/store/useWorkflowStore'

// FR-12: a field a Set Fields step adds is offered to every step after it
// before any Test run, as a transformation's target field already is. Before,
// it appeared only once a run had produced a sample that held it.
const paths = (n: Node, sources: any[] = []) =>
  renderHook(() => useNodeContext(n, null, sources, [])).result.current.availableFields.map(
    (f: { path: string }) => f.path,
  )

const graph = (setData: Record<string, any>) => {
  const src = { id: 'src', type: 'source', data: { ref_id: 'r1' } } as unknown as Node
  const set = { id: 'set', type: 'transformation', data: { transType: 'set', ...setData } } as unknown as Node
  const next = { id: 'next', type: 'transformation', data: { transType: 'filter_data' } } as unknown as Node
  const edges = [
    { id: 'e1', source: 'src', target: 'set' },
    { id: 'e2', source: 'set', target: 'next' },
  ] as Edge[]
  useWorkflowStore.setState({ nodes: [src, set, next], edges, nodeSamples: {} })
  return next
}

describe('useNodeContext: fields a Set Fields step adds', () => {
  beforeEach(() => useWorkflowStore.setState({ nodes: [], edges: [], nodeSamples: {} }))

  it('lists them before any Test run', () => {
    const next = graph({ 'column.status': "'paid'", 'column.customer.tier': 'gold' })
    expect(paths(next)).toEqual(expect.arrayContaining(['status', 'customer.tier']))
  })

  it('lists them under after. on a CDC source', () => {
    const next = graph({ 'column.status': "'paid'" })
    const cdc = [{ id: 'r1', config: { use_cdc: 'true' } }]
    expect(paths(next, cdc)).toContain('after.status')
  })

  it('lists the fields a Set step inside a pipeline adds', () => {
    const next = graph({ transType: 'pipeline', steps: JSON.stringify([{ transType: 'set', 'column.flag': 'true' }]) })
    expect(paths(next)).toContain('flag')
  })
})
