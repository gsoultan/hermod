import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { describe, expect, it, vi } from 'vitest'
import { FormLayoutBuilder } from '@/components/forms/FormLayoutBuilder'

// The builder draws its palette, canvas and settings at once, so each query
// walks a large page; on a busy CI runner one test took past vitest's 5 s default.
const BUILDER_TIMEOUT_MS = 20000

/**
 * The palette's "File Upload" added an image-only field, and no upload had a
 * size or count limit. Images and files are now separate fields, each saving
 * the limits the server checks.
 */
describe('upload fields', () => {
  it('saves a file field with its size and count limits', async () => {
    const onApply = vi.fn()
    render(<MantineProvider><FormLayoutBuilder opened onClose={vi.fn()} onApply={onApply} /></MantineProvider>)
    await userEvent.click(screen.getByRole('button', { name: /^File upload$/ }))
    // One change per box: typing key by key redraws the whole builder each
    // time, which took this test past its time limit on a busy CI runner.
    fireEvent.change(screen.getByLabelText(/Max size per file/i), { target: { value: '2' } })
    fireEvent.change(screen.getByLabelText(/Max files/i), { target: { value: '3' } })
    await userEvent.click(screen.getByRole('button', { name: /Save form/ }))
    const [fields] = onApply.mock.calls[0]
    expect(fields[0]).toMatchObject({ type: 'file', max_size_mb: 2, max_files: 3 })
  }, BUILDER_TIMEOUT_MS)

  it('still offers an image upload of its own', async () => {
    const onApply = vi.fn()
    render(<MantineProvider><FormLayoutBuilder opened onClose={vi.fn()} onApply={onApply} /></MantineProvider>)
    await userEvent.click(screen.getByRole('button', { name: /^Image upload$/ }))
    await userEvent.click(screen.getByRole('button', { name: /Save form/ }))
    expect(onApply.mock.calls[0][0][0]).toMatchObject({ type: 'image' })
  }, BUILDER_TIMEOUT_MS)
})
