import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { SidebarDrawer } from '@/pages/workflows/WorkflowEditor/components/SidebarDrawer'
import { useWorkflowStore } from '@/pages/workflows/WorkflowEditor/store/useWorkflowStore'
import { toStoreValues } from '@/pages/workflows/WorkflowEditor/hooks/useWorkflowInitialization'

/**
 * How much of a workflow's traffic is recorded step by step, and for how long.
 *
 * Recording is the largest writer to Hermod's own database: every step of a
 * recorded message is stored with its payload. The editor used to record every
 * message of every flow it saved, with no control to say otherwise, and its two
 * retention dropdowns were not connected to anything.
 */
describe('workflow settings: recording', () => {
  const initialState = useWorkflowStore.getState()

  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('[]', { status: 200, headers: { 'Content-Type': 'application/json' } })))
    useWorkflowStore.setState({ drawerOpened: true, drawerTab: 'settings' })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    useWorkflowStore.setState(initialState, true)
  })

  const renderDrawer = () =>
    render(
      <MantineProvider>
        <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
          <SidebarDrawer onDragStart={() => {}} onAddItem={() => {}} sources={[]} sinks={[]} />
        </QueryClientProvider>
      </MantineProvider>,
    )

  const pick = async (user: ReturnType<typeof userEvent.setup>, select: HTMLElement, label: string) => {
    await user.click(select)
    const dropdown = document.getElementById(select.getAttribute('aria-controls') || '') as HTMLElement
    const option = Array.from(dropdown.querySelectorAll('[role="option"]'))
      .find((o) => o.textContent === label) as HTMLElement
    await user.click(option)
  }

  it('a new workflow records one message in a hundred, not every message', () => {
    expect(initialState.traceSampleRate).toBe(0.01)
  })

  // The server omits trace_sample_rate when it is 0 (omitempty), and the editor
  // read the missing field as 1.0. A flow set to record nothing went back to
  // recording every message the next time anything in it was saved.
  it('a workflow stored with recording off stays off when loaded', () => {
    expect(toStoreValues({ id: 'wf1', name: 'Orders' }).traceSampleRate).toBe(0)
    expect(toStoreValues({ id: 'wf1', trace_sample_rate: 0.05 }).traceSampleRate).toBe(0.05)
  })

  it('shows the recording rate and changes it', async () => {
    const user = userEvent.setup()
    useWorkflowStore.setState({ traceSampleRate: 1 })
    renderDrawer()

    const select = screen.getByRole('combobox', { name: /record runs step by step/i })
    expect(select).toHaveValue('Every message')

    await pick(user, select, '1 in 100 messages')

    expect(useWorkflowStore.getState().traceSampleRate).toBe(0.01)
  })

  it('keeps a recording rate that is not one of the choices', () => {
    useWorkflowStore.setState({ traceSampleRate: 0.02 })
    renderDrawer()

    expect(screen.getByRole('combobox', { name: /record runs step by step/i })).toHaveValue('2 in 100 messages')
  })

  it('the trace retention choice is saved with the workflow', async () => {
    const user = userEvent.setup()
    useWorkflowStore.setState({ traceRetention: '7d' })
    renderDrawer()

    const select = screen.getByRole('combobox', { name: /trace retention/i })
    expect(select).toHaveValue('7 Days')
    await pick(user, select, '1 Day')

    expect(useWorkflowStore.getState().traceRetention).toBe('1d')
  })

  it('the audit log retention choice is saved with the workflow', async () => {
    const user = userEvent.setup()
    useWorkflowStore.setState({ auditRetention: '30d' })
    renderDrawer()

    const select = screen.getByRole('combobox', { name: /audit log retention/i })
    expect(select).toHaveValue('30 Days')
    await pick(user, select, '90 Days')

    expect(useWorkflowStore.getState().auditRetention).toBe('90d')
  })
})
