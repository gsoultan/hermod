import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { FormLayoutBuilder, type FormFieldItem } from '@/components/forms/FormLayoutBuilder'
import { headersFromText, headersToText } from '@/components/forms/optionsSource'

const BUILDER_TIMEOUT_MS = 20000

const open = (props: Partial<Parameters<typeof FormLayoutBuilder>[0]> = {}) => {
  const onApply = vi.fn()
  render(<MantineProvider><FormLayoutBuilder opened onClose={vi.fn()} onApply={onApply} {...props} /></MantineProvider>)
  return onApply
}
const save = async (onApply: ReturnType<typeof vi.fn>) => {
  await userEvent.click(screen.getByRole('button', { name: /Save form/ }))
  return onApply.mock.calls.at(-1) as [FormFieldItem[]]
}
const choice: FormFieldItem = { id: 'c', type: 'one', name: 'city', label: 'City', options: ['Jakarta'] }

afterEach(() => vi.unstubAllGlobals())

describe('options loaded from an API or a database', () => {
  it('reads and writes headers as Name: value lines', () => {
    expect(headersFromText('Authorization: Bearer {{secret.T}}\nbad line\n: x\nX-Key:  a:b ')).toEqual({
      Authorization: 'Bearer {{secret.T}}', 'X-Key': 'a:b',
    })
    expect(headersToText({ A: '1', B: '2' })).toBe('A: 1\nB: 2')
  })

  it('keeps typed-in options the default', async () => {
    const onApply = open({ initialFields: [choice] })
    await userEvent.click(screen.getByText('City'))
    expect(screen.getByRole('radio', { name: /Typed in/ })).toBeChecked()
    const [fields] = await save(onApply)
    expect(fields[0].options).toEqual(['Jakarta'])
    expect(fields[0].options_source).toBeUndefined()
  }, BUILDER_TIMEOUT_MS)

  it('saves an API source with its paths and headers', async () => {
    const onApply = open({ initialFields: [choice] })
    await userEvent.click(screen.getByText('City'))
    await userEvent.click(screen.getByRole('radio', { name: /API/ }))
    await userEvent.type(screen.getByLabelText('API address'), 'https://api.example.com/cities')
    await userEvent.type(screen.getByLabelText('Path to the list'), 'data')
    await userEvent.type(screen.getByLabelText('Value field'), 'id')
    await userEvent.type(screen.getByLabelText('Label field'), 'name')
    await userEvent.type(screen.getByLabelText('Headers'), 'X-Key: {{{{secret.K}}')
    const [fields] = await save(onApply)
    expect(fields[0].options_source).toMatchObject({
      kind: 'api', url: 'https://api.example.com/cities', items_path: 'data', value_path: 'id', label_path: 'name',
      headers: { 'X-Key': '{{secret.K}}' },
    })
  }, BUILDER_TIMEOUT_MS)

  it('offers only SQL connections in the form’s vhost and saves the query', async () => {
    const onApply = open({
      initialFields: [choice],
      vhost: 'sales',
      connections: [
        { id: 'p1', name: 'crm', type: 'postgres', vhost: 'sales' },
        { id: 'p2', name: 'ledger', type: 'postgres', vhost: 'finance' },
        { id: 'k1', name: 'events', type: 'kafka', vhost: 'sales' },
      ],
    })
    await userEvent.click(screen.getByText('City'))
    await userEvent.click(screen.getByRole('radio', { name: /Database/ }))
    await userEvent.click(screen.getByPlaceholderText('Choose a connection'))
    expect(screen.queryByText('ledger (postgres)')).not.toBeInTheDocument()
    expect(screen.queryByText('events (kafka)')).not.toBeInTheDocument()
    await userEvent.click(screen.getByText('crm (postgres)'))
    await userEvent.type(screen.getByLabelText('Query'), 'SELECT id, name FROM city')
    const [fields] = await save(onApply)
    expect(fields[0].options_source).toMatchObject({ kind: 'database', source_id: 'p1', query: 'SELECT id, name FROM city' })
  }, BUILDER_TIMEOUT_MS)

  it('tests the source on the server and shows what loaded', async () => {
    const fetchMock = vi.fn(async (url: string) => url === '/api/form-options/test'
      ? new Response(JSON.stringify({ options: [{ value: 'JKT', label: 'Jakarta' }], count: 1 }), { status: 200 })
      : new Response(JSON.stringify({ url: '/forms/_preview/x' }), { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)
    open({ vhost: 'sales', initialFields: [{ ...choice, options_source: { kind: 'api', url: 'https://api.example.com' } }] })
    await userEvent.click(screen.getByText('City'))
    await userEvent.click(screen.getByRole('button', { name: 'Test' }))
    expect(await screen.findByText('1 option loaded')).toBeInTheDocument()
    expect(screen.getByText('Jakarta')).toBeInTheDocument()
    const call = fetchMock.mock.calls.find(([u]) => u === '/api/form-options/test') as unknown as [string, RequestInit]
    expect(JSON.parse(String(call[1].body))).toEqual({ vhost: 'sales', source: { kind: 'api', url: 'https://api.example.com' } })
  }, BUILDER_TIMEOUT_MS)

  it('says why a test failed', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: 'no list found at "rows"' }), { status: 422 })))
    open({ initialFields: [{ ...choice, options_source: { kind: 'api', url: 'https://api.example.com', items_path: 'rows' } }] })
    await userEvent.click(screen.getByText('City'))
    await userEvent.click(screen.getByRole('button', { name: 'Test' }))
    expect(await screen.findByText('no list found at "rows"')).toBeInTheDocument()
  }, BUILDER_TIMEOUT_MS)
})
