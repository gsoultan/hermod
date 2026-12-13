import { describe, it, expect, beforeEach, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { MantineProvider } from '@mantine/core'
import type { Edge } from '@xyflow/react'
import { SequentialSection } from '@/components/workflow/Sink/SequentialSection'
import { useWorkflowStore } from '@/pages/workflows/WorkflowEditor/store/useWorkflowStore'

const pg = { type: 'postgres', config: { column_mappings: [{ target_column: 'id' }, { target_column: 'total' }] } }

const renderSection = (data: Record<string, any>, update = vi.fn()) => {
  render(
    <MantineProvider>
      <SequentialSection nodeId="store" data={data} sink={pg} updateNodeConfig={update} />
    </MantineProvider>,
  )
  return update
}

describe('SequentialSection', () => {
  beforeEach(() => {
    useWorkflowStore.setState({
      edges: [
        { id: 'e1', source: 'src', target: 'store' },
        { id: 'e2', source: 'store', target: 'next', sourceHandle: 'success' },
      ] as Edge[],
      testResults: null,
    })
  })

  // A blank field is not "pass the record on unchanged": the engine always
  // puts the answer under the sink's default.
  it('shows the default answer field and the fields under it', () => {
    renderSection({ sequential: true })
    expect(screen.getByPlaceholderText('row')).toBeTruthy()
    expect(screen.getByText('row.id')).toBeTruthy()
    expect(screen.getByText('row.written_at')).toBeTruthy()
  })

  // Turning Continue off used to leave the steps after the sink connected to
  // an output that no longer exists.
  it('asks before turning off, then removes the connections out of the sink', () => {
    const update = renderSection({ sequential: true })
    fireEvent.click(screen.getByRole('switch'))
    expect(update).not.toHaveBeenCalled()
    fireEvent.click(screen.getByText('Remove and turn off'))
    expect(update).toHaveBeenCalledWith('store', { sequential: false })
    expect(useWorkflowStore.getState().edges.map((e) => e.id)).toEqual(['e1'])
  })

  it('keeps it on when the confirm is dismissed', () => {
    const update = renderSection({ sequential: true })
    fireEvent.click(screen.getByRole('switch'))
    fireEvent.click(screen.getByText('Keep it on'))
    expect(update).not.toHaveBeenCalled()
    expect(useWorkflowStore.getState().edges).toHaveLength(2)
  })

  it('shows the answer from the last Test', () => {
    useWorkflowStore.setState({
      testResults: [{ node_id: 'store', payload: { total: 5, row: { id: 77, preview: true } } }],
    })
    renderSection({ sequential: true })
    expect(screen.getByTestId('sink-sequential-last-answer').textContent).toContain('"id": 77')
  })

  // FR-13: step 4 runs the preview itself, rather than sending the operator
  // back to the canvas's Test button.
  it('runs the preview from step 4', () => {
    const run = vi.fn()
    render(
      <MantineProvider>
        <SequentialSection nodeId="store" data={{ sequential: true }} sink={pg} updateNodeConfig={vi.fn()} onRunPreview={run} />
      </MantineProvider>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Run preview' }))
    expect(run).toHaveBeenCalledTimes(1)
  })

  it('says a database preview is rolled back and a send is sampled', () => {
    render(
      <MantineProvider>
        <SequentialSection nodeId="store" data={{ sequential: true }} sink={pg} updateNodeConfig={vi.fn()} onRunPreview={vi.fn()} />
      </MantineProvider>,
    )
    expect(screen.getByTestId('sink-sequential-last-answer').textContent).toContain('rolled back')
  })
})
