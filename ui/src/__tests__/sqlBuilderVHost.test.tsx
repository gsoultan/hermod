import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { http, HttpResponse } from 'msw'
import { describe, it, expect } from 'vitest'
import { server } from '../test/setupTests'
import { SQLQueryBuilder } from '@/components/forms/SQLQueryBuilder'

// A connection whose host, user and password are {{secret.NAME}} references
// saved in its vhost can only be opened in that vhost. The builder used to send
// { type, config } alone, so the server looked the references up as global
// secrets and the query failed with "unresolved reference(s): secret ..."
// while Test Connection on the same connection, which sends its vhost, passed.
const CONFIG = { host: '{{secret.DB_HOST}}', password: '{{secret.DB_PASSWORD}}' }

function renderBuilder(vhost?: string) {
  return render(
    <MantineProvider>
      <SQLQueryBuilder type="source" sourceType="postgres" config={CONFIG} vhost={vhost} initialQuery="SELECT 1" />
    </MantineProvider>,
  )
}

describe('SQL builder vhost', () => {
  it('sends the connection’s vhost with the query and the speed check', async () => {
    const sent: Record<string, any> = {}
    server.use(
      http.post('/api/sources/query', async ({ request }) => {
        sent.query = await request.json()
        return HttpResponse.json([{ '?column?': 1 }])
      }),
      http.post('/api/sources/query/speed-check', async ({ request }) => {
        sent.speed = await request.json()
        return HttpResponse.json({ error: 'not checked' }, { status: 422 })
      }),
    )
    renderBuilder('athena')

    await userEvent.click(screen.getByRole('button', { name: 'Run Query' }))
    await waitFor(() => expect(sent.query).toBeDefined())
    expect(sent.query.config).toEqual({ type: 'postgres', vhost: 'athena', config: CONFIG })

    await userEvent.click(screen.getByRole('button', { name: 'Check speed' }))
    await waitFor(() => expect(sent.speed).toBeDefined())
    expect(sent.speed.config).toEqual({ type: 'postgres', vhost: 'athena', config: CONFIG })
  })

  it('sends no vhost for a connection that has none', async () => {
    let sent: any = null
    server.use(http.post('/api/sources/query', async ({ request }) => {
      sent = await request.json()
      return HttpResponse.json([])
    }))
    renderBuilder()
    await userEvent.click(screen.getByRole('button', { name: 'Run Query' }))
    await waitFor(() => expect(sent).not.toBeNull())
    expect(sent.config).toEqual({ type: 'postgres', config: CONFIG })
  })
})
