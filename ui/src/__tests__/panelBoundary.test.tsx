import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PanelBoundary } from '@/components/common/PanelBoundary'
import { ErrorBoundary } from '@/components/layout/ErrorBoundary'

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  useRouter: () => ({ invalidate: vi.fn() }),
}))

let broken = true
function Fragile({ label }: { label: string }) {
  if (broken) throw new Error(`${label} broke`)
  return <p>{label} is fine</p>
}

/**
 * Only the whole page had an error boundary, so one card or drawer that threw
 * replaced every page with "Oops! System Interruption", including the parts
 * that worked. A panel boundary keeps the failure to the panel.
 */
describe('PanelBoundary', () => {
  beforeEach(() => {
    broken = true
    // The errors below are the point of these tests.
    vi.spyOn(console, 'error').mockImplementation(() => {})
  })
  afterEach(() => vi.restoreAllMocks())

  it('shows the failure in the panel and leaves the rest of the page alone', () => {
    render(
      <MantineProvider>
        <PanelBoundary name="Needs you"><Fragile label="needs-you" /></PanelBoundary>
        <p>the rest of the page</p>
      </MantineProvider>,
    )
    expect(screen.getByText('Needs you could not be shown')).toBeInTheDocument()
    expect(screen.getByText('needs-you broke')).toBeInTheDocument()
    expect(screen.getByText('the rest of the page')).toBeInTheDocument()
  })

  it('draws the panel again on Try again', async () => {
    const user = userEvent.setup()
    render(<MantineProvider><PanelBoundary name="Flows"><Fragile label="flows" /></PanelBoundary></MantineProvider>)
    broken = false
    await user.click(screen.getByRole('button', { name: /try again/i }))
    expect(screen.getByText('flows is fine')).toBeInTheDocument()
  })

  it('starts over when its reset key changes', () => {
    const { rerender } = render(
      <MantineProvider><PanelBoundary name="Step" resetKey="a"><Fragile label="step" /></PanelBoundary></MantineProvider>,
    )
    broken = false
    rerender(<MantineProvider><PanelBoundary name="Step" resetKey="b"><Fragile label="step" /></PanelBoundary></MantineProvider>)
    expect(screen.getByText('step is fine')).toBeInTheDocument()
  })
})

// The page boundary never reset: after one page crashed, the error page stayed
// up on every page the sidebar led to until the browser was reloaded.
describe('page ErrorBoundary', () => {
  beforeEach(() => {
    broken = true
    vi.spyOn(console, 'error').mockImplementation(() => {})
  })
  afterEach(() => vi.restoreAllMocks())

  it('shows the next page after a navigation', () => {
    const { rerender } = render(
      <MantineProvider><ErrorBoundary resetKey="/a"><Fragile label="page a" /></ErrorBoundary></MantineProvider>,
    )
    expect(screen.getByText(/system interruption/i)).toBeInTheDocument()
    broken = false
    rerender(<MantineProvider><ErrorBoundary resetKey="/b"><Fragile label="page b" /></ErrorBoundary></MantineProvider>)
    expect(screen.getByText('page b is fine')).toBeInTheDocument()
  })
})
