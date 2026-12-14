import { describe, it, expect, beforeEach } from 'vitest'
import { renderHook } from '@testing-library/react'
import type { Node, Edge } from '@xyflow/react'
import { useNodeContext } from '@/pages/workflows/WorkflowEditor/hooks/useNodeContext'
import { useWorkflowStore } from '@/pages/workflows/WorkflowEditor/store/useWorkflowStore'

// A WhatsApp send that continues, followed by one step on each output.
const whatsapp = { id: 'wa', name: 'WhatsApp', type: 'panmail', config: { channel: 'whatsapp' } }
const store = { id: 'pg', name: 'Orders DB', type: 'postgres', config: {} }

const graph = (sinkData: Record<string, any>) => {
  const src = { id: 'src', type: 'source', data: { ref_id: 'r1' } } as unknown as Node
  const send = { id: 'send', type: 'sink', data: { ref_id: 'wa', ...sinkData } } as unknown as Node
  const ok = { id: 'ok', type: 'sink', data: { ref_id: 'pg' } } as unknown as Node
  const bad = { id: 'bad', type: 'sink', data: { ref_id: 'pg' } } as unknown as Node
  const edges = [
    { id: 'e1', source: 'src', target: 'send' },
    { id: 'e2', source: 'send', target: 'ok', sourceHandle: 'success' },
    { id: 'e3', source: 'send', target: 'bad', sourceHandle: 'error' },
  ] as Edge[]
  useWorkflowStore.setState({ nodes: [src, send, ok, bad], edges, nodeSamples: { src: { phone: '+62' } } })
  return { ok, bad }
}

const paths = (n: Node) =>
  renderHook(() => useNodeContext(n, null, [], [whatsapp, store])).result.current.availableFields.map(
    (f: { path: string }) => f.path,
  )

describe('useNodeContext: the answer a continuing sink passes on', () => {
  beforeEach(() => useWorkflowStore.setState({ nodes: [], edges: [], nodeSamples: {} }))

  // The engine always writes the answer, under "sent" when the node names no
  // field. The editor used to offer nothing until a field was typed in.
  it('offers the default field when the node names none', () => {
    const { ok } = graph({ sequential: true })
    expect(paths(ok)).toEqual(expect.arrayContaining([
      'sent.message_id', 'sent.status', 'sent.deliveries', 'sent.written_at', 'sent.attempts',
    ]))
  })

  it('uses the field the node names', () => {
    const { ok } = graph({ sequential: true, answerField: 'receipt' })
    const got = paths(ok)
    expect(got).toContain('receipt.message_id')
    expect(got).not.toContain('sent.message_id')
  })

  // The Failed output carries why the write failed, not a message id.
  it('offers the failure fields on the Failed output', () => {
    const { bad } = graph({ sequential: true })
    const got = paths(bad)
    expect(got).toEqual(expect.arrayContaining(['sent.error', 'sent.error_code', 'sent.attempts']))
    expect(got).not.toContain('sent.message_id')
  })

  it('offers nothing when the sink does not continue', () => {
    const { ok } = graph({ sequential: false })
    expect(paths(ok).some((p: string) => p.startsWith('sent.'))).toBe(false)
  })
})
