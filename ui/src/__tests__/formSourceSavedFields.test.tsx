import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { OtherSourceConfig } from '@/components/workflow/Source/OtherSourceConfig'

/**
 * "After save the fields can't be shown."
 *
 * Two faults stacked. The saved list came back from the server as JSON text,
 * which the summary and the builder both ignored. And the builder copied its
 * fields into state once, when it was first mounted — before an existing
 * source's config had loaded — so opening it showed what it was born with,
 * not what was saved.
 */
const saved = JSON.stringify([
  { id: 'f1', type: 'text', name: 'first_name', label: 'First name' },
  { id: 'f2', type: 'email', name: 'email', label: 'Work email', required: true },
])

function Harness({ initial }: { initial: Record<string, any> }) {
  const [config, setConfig] = useState(initial)
  return (
    <MantineProvider>
      <button onClick={() => setConfig((c) => ({ ...c, fields: saved }))}>load saved</button>
      <OtherSourceConfig sourceType="form" config={config} updateConfig={(k, v) => setConfig((c) => ({ ...c, [k]: v }))} />
    </MantineProvider>
  )
}

describe('a saved form source', () => {
  it('lists its saved fields', () => {
    render(<Harness initial={{ path: '/api/forms/contact', fields: saved }} />)
    expect(screen.getByText('2 fields')).toBeInTheDocument()
    expect(screen.getByText('Work email')).toBeInTheDocument()
  })

  it('opens the builder with the fields that were saved, even when they load after it mounted', async () => {
    render(<Harness initial={{ path: '/api/forms/contact' }} />)
    await userEvent.click(screen.getByRole('button', { name: 'load saved' }))
    await userEvent.click(screen.getByRole('button', { name: /Configure Form Fields/ }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getAllByText('Work email').length).toBeGreaterThan(0)
    expect(within(dialog).getAllByText('First name').length).toBeGreaterThan(0)
  })
})
