import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { describe, expect, it, vi } from 'vitest'
import { ErrorPage } from '@/pages/system/ErrorPage'

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  useRouter: () => ({ invalidate: vi.fn() }),
}))

/**
 * A route can throw anything, not only an Error: a string, a fetch Response,
 * a plain object. The router passed it straight to ErrorPage, which read
 * `.name` and `.message` off it, so a thrown string showed
 * "undefined: Unknown error" and the one thing that said what went wrong was
 * lost. TanStack Router 1.171 now types the value as `unknown`, which is what
 * it always was at run time.
 */
const openDetails = async () => {
  await userEvent.setup().click(screen.getByRole('button', { name: /technical details/i }))
}

describe('ErrorPage', () => {
  it('shows the text of a thrown string', async () => {
    render(
      <MantineProvider>
        <ErrorPage error={'replication slot is gone'} reset={() => {}} />
      </MantineProvider>,
    )
    await openDetails()
    expect(screen.getByText(/replication slot is gone/)).toBeInTheDocument()
    expect(screen.queryByText(/undefined/)).not.toBeInTheDocument()
  })

  it('still shows an Error by name and message', async () => {
    render(
      <MantineProvider>
        <ErrorPage error={new TypeError('x is not a function')} reset={() => {}} />
      </MantineProvider>,
    )
    await openDetails()
    expect(screen.getAllByText(/TypeError: x is not a function/).length).toBeGreaterThan(0)
  })
})
