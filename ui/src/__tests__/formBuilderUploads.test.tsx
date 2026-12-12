import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { describe, expect, it, vi } from 'vitest'
import { FormLayoutBuilder } from '@/components/forms/FormLayoutBuilder'

/**
 * The palette's "File Upload" added an image-only field, and no upload had a
 * size or count limit. Images and files are now separate fields, each saving
 * the limits the server checks.
 */
describe('upload fields', () => {
  it('saves a file field with its size and count limits', async () => {
    const onApply = vi.fn()
    render(<MantineProvider><FormLayoutBuilder opened onClose={vi.fn()} onApply={onApply} /></MantineProvider>)
    await userEvent.click(screen.getByRole('button', { name: /^File Upload$/ }))
    await userEvent.click(screen.getByRole('tab', { name: /Validation/ }))
    await userEvent.clear(screen.getByLabelText(/Max size per file/i))
    await userEvent.type(screen.getByLabelText(/Max size per file/i), '2')
    await userEvent.clear(screen.getByLabelText(/Max files/i))
    await userEvent.type(screen.getByLabelText(/Max files/i), '3')
    await userEvent.click(screen.getByRole('button', { name: /Save Form Layout/ }))
    const [fields] = onApply.mock.calls[0]
    expect(fields[0]).toMatchObject({ type: 'file', max_size_mb: 2, max_files: 3 })
  })

  it('still offers an image upload of its own', async () => {
    const onApply = vi.fn()
    render(<MantineProvider><FormLayoutBuilder opened onClose={vi.fn()} onApply={onApply} /></MantineProvider>)
    await userEvent.click(screen.getByRole('button', { name: /^Image Upload$/ }))
    await userEvent.click(screen.getByRole('button', { name: /Save Form Layout/ }))
    expect(onApply.mock.calls[0][0][0]).toMatchObject({ type: 'image' })
  })
})
