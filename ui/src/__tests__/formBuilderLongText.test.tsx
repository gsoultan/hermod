import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { describe, expect, it, vi } from 'vitest'
import { FormLayoutBuilder } from '@/components/forms/FormLayoutBuilder'

/**
 * There was no multiline text field. The public form page could already draw
 * a textarea, but the builder offered no way to add one.
 */
describe('the long text field', () => {
  it('is offered by the builder and saved as a textarea with its length limits', async () => {
    const onApply = vi.fn()
    render(<MantineProvider><FormLayoutBuilder opened onClose={vi.fn()} onApply={onApply} /></MantineProvider>)
    await userEvent.click(screen.getByRole('button', { name: /^Long Text$/ }))
    await userEvent.click(screen.getByRole('tab', { name: /Validation/ }))
    await userEvent.type(screen.getByLabelText(/Max length/i), '500')
    await userEvent.click(screen.getByRole('button', { name: /Save Form Layout/ }))
    const [fields] = onApply.mock.calls[0]
    expect(fields).toHaveLength(1)
    expect(fields[0]).toMatchObject({ type: 'textarea', label: 'New Long text', max_length: 500 })
  })
})
