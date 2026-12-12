import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { FormLayoutBuilder, type FormFieldItem } from '@/components/forms/FormLayoutBuilder'

// The builder draws its palette, canvas and settings at once, so each query
// walks a large page; on a busy CI runner one test took past vitest's 5 s default.
const BUILDER_TIMEOUT_MS = 20000

const open = (props: Partial<Parameters<typeof FormLayoutBuilder>[0]> = {}) => {
  const onApply = vi.fn()
  render(<MantineProvider><FormLayoutBuilder opened onClose={vi.fn()} onApply={onApply} {...props} /></MantineProvider>)
  return onApply
}
const save = async (onApply: ReturnType<typeof vi.fn>) => {
  await userEvent.click(screen.getByRole('button', { name: /Save form/ }))
  return onApply.mock.calls.at(-1) as [FormFieldItem[], string, string, Record<string, unknown>]
}

afterEach(() => vi.unstubAllGlobals())

describe('the redesigned form builder', () => {
  it('groups its fields and finds one by name', async () => {
    open()
    for (const g of ['Text', 'Numbers and dates', 'Choices', 'Uploads', 'Layout', 'Advanced']) {
      expect(screen.getAllByText(g).length).toBeGreaterThan(0)
    }
    await userEvent.type(screen.getByLabelText('Search fields'), 'pho')
    expect(screen.getByRole('button', { name: 'Phone' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Email' })).not.toBeInTheDocument()
  }, BUILDER_TIMEOUT_MS)

  it('saves each new kind of field with the type the server checks', async () => {
    const onApply = open()
    for (const name of ['Phone', 'Website', 'Rating', 'Consent checkbox', 'Checkboxes', 'Signature', 'Repeating group', 'Calculated', 'Hidden value']) {
      await userEvent.click(screen.getByRole('button', { name }))
    }
    const [fields] = await save(onApply)
    expect(fields.map((f) => f.type)).toEqual(['phone', 'url', 'rating', 'consent', 'multiple', 'signature', 'table', 'calculated', 'hidden'])
    expect(fields[2]).toMatchObject({ max: 5 })
    expect(fields[3]).toMatchObject({ label: 'I agree to the terms', required: true })
    expect(fields[4]).toMatchObject({ render: 'checkbox' })
    expect(fields[6].table?.columns).toHaveLength(2)
  }, BUILDER_TIMEOUT_MS)

  it('keeps a calculation’s formula', async () => {
    const onApply = open()
    await userEvent.click(screen.getByRole('button', { name: 'Calculated' }))
    await userEvent.type(screen.getByLabelText('Formula'), 'price * qty')
    const [fields] = await save(onApply)
    expect(fields[0]).toMatchObject({ type: 'calculated', formula: 'price * qty', decimals: 2 })
  }, BUILDER_TIMEOUT_MS)

  it('saves a rule that shows a field only for some answers', async () => {
    const onApply = open({
      initialFields: [
        { id: 'a', type: 'one', name: 'kind', label: 'Kind', options: ['Person', 'Company'] },
        { id: 'b', type: 'text', name: 'company', label: 'Company' },
      ],
    })
    await userEvent.click(screen.getByTestId('canvas-b'))
    await userEvent.click(screen.getByRole('tab', { name: /Rules/ }))
    await userEvent.click(screen.getAllByLabelText('Question')[0])
    await userEvent.click(await screen.findByRole('option', { name: 'Kind', hidden: true }))
    await userEvent.click(screen.getAllByLabelText('Value')[0])
    await userEvent.click(await screen.findByRole('option', { name: 'Company', hidden: true }))
    const [fields] = await save(onApply)
    expect(fields[1]).toMatchObject({ dependsOn: 'kind', value: 'Company' })
  }, BUILDER_TIMEOUT_MS)

  it('saves the form’s style and warns about colours that cannot be read', async () => {
    const onApply = open()
    await userEvent.click(screen.getByRole('tab', { name: /Style/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Dark theme' }))
    expect(screen.getByText(/Every colour pair reads/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Accent #7c3aed' }))
    const text = screen.getByLabelText('Text')
    await userEvent.clear(text)
    await userEvent.type(text, '#1f2937')
    expect(await screen.findByText(/Text in fields is 1\.0:1/)).toBeInTheDocument()
    const [, , , style] = await save(onApply)
    expect(style).toMatchObject({ theme: 'dark', accent: '#7c3aed', text: '#1f2937' })
  }, BUILDER_TIMEOUT_MS)

  it('previews the real page at phone width', async () => {
    const fetchMock = vi.fn(async () => new Response(JSON.stringify({ url: '/forms/_preview/abc' }), { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)
    open({ initialFields: [{ id: 'a', type: 'text', name: 'n', label: 'Name' }] })
    await userEvent.click(screen.getByRole('radio', { name: /Phone/ }))
    await userEvent.click(screen.getByRole('radio', { name: /Preview/ }))
    const frame = await screen.findByTitle('Phone preview')
    expect(frame).toHaveAttribute('src', '/forms/_preview/abc')
    expect(frame.getAttribute('style')).toContain('width: 390px')
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    expect(url).toBe('/api/form-preview')
    expect(JSON.parse(String(init.body))).toMatchObject({ fields: [{ name: 'n' }], form_style: { theme: 'light' } })
    await waitFor(() => expect(within(document.body).getByTitle('Phone preview')).toBeInTheDocument())
  }, BUILDER_TIMEOUT_MS)
})
