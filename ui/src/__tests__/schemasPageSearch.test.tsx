import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { describe, expect, it } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import { SchemasPage } from '@/pages/system/SchemasPage'

/**
 * The schema registry listed every schema with no way to look one up: finding
 * a contract among many meant reading the whole table.
 */

const schema = (id: string, name: string, type = 'json') =>
  ({ id, name, type, version: 1, created_at: '2026-10-01T08:00:00Z' })

function renderPage() {
  signInAs('Editor')
  server.use(
    http.get('/api/schemas', () => HttpResponse.json([
      schema('s1', 'user-events'),
      schema('s2', 'order-created', 'avro'),
      schema('s3', 'invoice-paid', 'protobuf'),
    ])),
  )
  render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <SchemasPage />
      </QueryClientProvider>
    </MantineProvider>,
  )
}

describe('Schema registry search', () => {
  it('finds a schema by any part of its name, ignoring case', async () => {
    const user = userEvent.setup()
    renderPage()

    await screen.findByText('user-events')
    await user.type(screen.getByRole('searchbox', { name: /search schemas/i }), 'ORDER')

    expect(screen.getByText('order-created')).toBeInTheDocument()
    expect(screen.queryByText('user-events')).toBeNull()
    expect(screen.queryByText('invoice-paid')).toBeNull()
  })

  it('finds a schema by its type', async () => {
    const user = userEvent.setup()
    renderPage()

    await screen.findByText('user-events')
    await user.type(screen.getByRole('searchbox', { name: /search schemas/i }), 'protobuf')

    expect(screen.getByText('invoice-paid')).toBeInTheDocument()
    expect(screen.queryByText('user-events')).toBeNull()
  })

  it('says nothing matched, rather than that no schema is registered', async () => {
    const user = userEvent.setup()
    renderPage()

    await screen.findByText('user-events')
    await user.type(screen.getByRole('searchbox', { name: /search schemas/i }), 'nope')

    expect(await screen.findByText(/no schemas match "nope"/i)).toBeInTheDocument()
    expect(screen.queryByText(/no schemas registered yet/i)).toBeNull()
  })
})
