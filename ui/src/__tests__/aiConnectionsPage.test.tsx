import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { useEffect, type ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import { VHostProvider, useVHost } from '@/context/VHostContext'
import { ConfirmProvider } from '@/components/common/ConfirmProvider'
import { AIConnectionsPage } from '@/pages/ai/AIConnectionsPage'
import { AI_CONNECTION_NAME_PATTERN, residencyAllows, type AIConnectionEntry, type AIConnectionsReport } from '@/lib/aiConnections'

vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<object>()),
  Link: ({ to, params, children }: { to: string; params: { id: string }; children: ReactNode }) => (
    <a href={to.replace('$id', params.id)}>{children}</a>
  ),
}))

/**
 * AI connections: what a vhost saves once and its AI steps choose by name,
 * and the rule that says where the vhost may send data for AI.
 */

const claude: AIConnectionEntry = {
  name: 'Claude Frankfurt', provider: 'bedrock', model: 'eu.anthropic.model', region: 'eu-central-1',
  api_key: '{{secret.AWS_KEY}}', place: 'eu-*', allowed: true, used_by: [{ id: 'wf-1', name: 'Triage mail' }],
}
const spare: AIConnectionEntry = {
  name: 'Spare', provider: 'openai', model: 'some-model', api_key: '{{secret.OPENAI_KEY}}', place: '', allowed: true, used_by: [],
}

function api(connections: AIConnectionEntry[], residency: AIConnectionsReport['residency'] = { restricted: false }) {
  let state: AIConnectionsReport = { vhost: 'tenant-a', residency, connections }
  const calls: Array<{ method: string; path: string; body?: any }> = []
  const root = '/api/vhosts/:vhost/ai'
  server.use(
    http.get(`${root}/connections`, () => HttpResponse.json(state)),
    http.get('/api/vhosts/:vhost/secrets', () => HttpResponse.json({ data: [{ name: 'AWS_KEY' }, { name: 'OPENAI_KEY' }] })),
    http.put(`${root}/connections/:name`, async ({ params, request }) => {
      const body = (await request.json()) as any
      calls.push({ method: 'PUT', path: String(params.name), body })
      state = { ...state, connections: [...state.connections.filter((c) => c.name !== params.name), { ...body, place: '', allowed: true, used_by: [] }] }
      return HttpResponse.json(state)
    }),
    http.delete(`${root}/connections/:name`, ({ params }) => {
      calls.push({ method: 'DELETE', path: String(params.name) })
      state = { ...state, connections: state.connections.filter((c) => c.name !== params.name) }
      return HttpResponse.json(state)
    }),
    http.post(`${root}/connections/test`, async ({ request }) => {
      const body = (await request.json()) as any
      calls.push({ method: 'TEST', path: body.name, body })
      return HttpResponse.json(body.provider === 'openai'
        ? { ok: false, latency_ms: 12, error: 'openai: invalid api key' }
        : { ok: true, model: body.model, latency_ms: 420 })
    }),
    http.put(`${root}/residency`, async ({ request }) => {
      const body = (await request.json()) as any
      calls.push({ method: 'RULE', path: '', body })
      state = { ...state, residency: body }
      return HttpResponse.json(state)
    }),
  )
  return calls
}

function SelectVHost({ vhost }: { vhost: string }) {
  const { setSelectedVHost, setAvailableVHosts } = useVHost()
  useEffect(() => {
    setSelectedVHost(vhost)
    setAvailableVHosts([vhost])
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])
  return null
}

function renderPage(role = 'Editor') {
  signInAs(role)
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <MantineProvider env="test">
      <QueryClientProvider client={qc}>
        <VHostProvider>
          <ConfirmProvider>
            <SelectVHost vhost="tenant-a" />
            <AIConnectionsPage />
          </ConfirmProvider>
        </VHostProvider>
      </QueryClientProvider>
    </MantineProvider>,
  )
  return userEvent.setup()
}

const option = async (name: string) => screen.findByRole('option', { name, hidden: true })

describe('AI connections page', () => {
  it('lists each connection with where it handles data and who uses it', async () => {
    api([claude, { ...spare, allowed: false }], { restricted: true, regions: ['eu-*'] })
    renderPage()
    const row = (await screen.findByText('Claude Frankfurt')).closest('tr')!
    expect(within(row).getByText('Amazon Bedrock')).toBeInTheDocument()
    expect(within(row).getByText('eu-*')).toBeInTheDocument()
    expect(within(row).getByRole('link', { name: 'Triage mail' })).toHaveAttribute('href', '/workflows/wf-1')
    expect(within(screen.getByText('Spare').closest('tr')!).getByText(/unknown, not allowed/i)).toBeInTheDocument()
  })

  it('adds a Bedrock connection with its key as a secret reference', async () => {
    const calls = api([])
    const user = renderPage()
    await user.click((await screen.findAllByRole('button', { name: /add connection/i }))[0])
    const dialog = await screen.findByRole('dialog')
    await user.type(within(dialog).getByRole('textbox', { name: /^name/i }), 'Claude EU')
    await user.click(within(dialog).getByRole('combobox', { name: /^provider/i }))
    await user.click(await option('Amazon Bedrock'))

    // Nothing is sent while the region and the key are missing.
    await user.click(within(dialog).getByRole('button', { name: /save connection/i }))
    expect(within(dialog).getByText(/choose where it is called/i)).toBeInTheDocument()
    expect(within(dialog).getByText(/choose the secret that holds the key/i)).toBeInTheDocument()
    expect(calls).toEqual([])

    await user.type(within(dialog).getByRole('combobox', { name: /^region/i }), 'eu-central-1')
    await user.type(within(dialog).getByRole('combobox', { name: /api key secret/i }), 'AWS_KEY')
    await user.click(within(dialog).getByRole('button', { name: /save connection/i }))
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0]).toMatchObject({
      method: 'PUT', path: 'Claude EU', body: { provider: 'bedrock', region: 'eu-central-1', api_key: '{{secret.AWS_KEY}}' },
    })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(screen.getByText('Claude EU')).toBeInTheDocument()
  })

  it('refuses to add one over a name already taken', async () => {
    const calls = api([spare])
    const user = renderPage()
    await user.click(await screen.findByRole('button', { name: /add connection/i }))
    const dialog = await screen.findByRole('dialog')
    await user.type(within(dialog).getByRole('textbox', { name: /^name/i }), 'Spare')
    await user.click(within(dialog).getByRole('button', { name: /save connection/i }))
    expect(within(dialog).getByText(/already has a connection of that name/i)).toBeInTheDocument()
    expect(calls).toEqual([])
  })

  it('keeps what the form does not show when it saves an edit', async () => {
    const calls = api([{ ...claude, auth_header: 'X-Key', declared_location: 'eu-central-1' }])
    const user = renderPage()
    await user.click(await screen.findByRole('button', { name: 'Edit Claude Frankfurt' }))
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: /save connection/i }))
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0].body).toMatchObject({ auth_header: 'X-Key', declared_location: 'eu-central-1' })
    expect(calls[0].body).not.toHaveProperty('used_by')
    expect(calls[0].body).not.toHaveProperty('place')
  })

  it('tests a saved connection and shows what the provider said', async () => {
    api([claude, spare])
    const user = renderPage()
    await user.click(await screen.findByRole('button', { name: 'Test Claude Frankfurt' }))
    expect(await screen.findByText('Claude Frankfurt works')).toBeInTheDocument()
    expect(screen.getByText(/answered in 420 ms/i)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Test Spare' }))
    expect(await screen.findByText('The test of Spare failed')).toBeInTheDocument()
    expect(screen.getByText('openai: invalid api key')).toBeInTheDocument()
  })

  it('deletes an unused connection after confirming, and never one in use', async () => {
    const calls = api([claude, spare])
    const user = renderPage()
    await user.click(await screen.findByRole('button', { name: 'Delete Claude Frankfurt' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Delete Spare' }))
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: /delete connection/i }))
    await waitFor(() => expect(calls).toEqual([{ method: 'DELETE', path: 'Spare' }]))
  })

  it('lets an administrator limit AI data to regions, naming what stops', async () => {
    const calls = api([claude, { ...spare, used_by: [{ id: 'wf-2', name: 'Summaries' }] }])
    const user = renderPage('Administrator')
    await user.click(await screen.findByRole('radio', { name: /and these regions/i }))
    await user.click(screen.getByRole('button', { name: 'Europe' }))
    await user.click(screen.getByRole('button', { name: /save rule/i }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent(/Flows that use Spare stop/)
    expect(dialog).not.toHaveTextContent(/Claude Frankfurt/)
    await user.click(within(dialog).getByRole('button', { name: /apply limit/i }))
    await waitFor(() => expect(calls).toEqual([{ method: 'RULE', path: '', body: { restricted: true, regions: ['eu-*', 'europe-*'] } }]))
  })

  it('shows an Editor the rule but not the means to change it', async () => {
    api([claude], { restricted: true, regions: [] })
    renderPage('Editor')
    expect(await screen.findByText(/Allowed: self-hosted AI servers only/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /save rule/i })).toBeNull()
  })

  it('lets a Viewer read and change nothing', async () => {
    api([claude])
    renderPage('Viewer')
    expect(await screen.findByText('Claude Frankfurt')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /add connection|edit|delete|test/i })).toBeNull()
  })
})

// The same answers as Policy.Allows and ValidName in pkg/llm/connections.
describe('rules mirrored from the server', () => {
  it('allows a place the way the server does', () => {
    const eu = { restricted: true, regions: ['eu-*'] }
    expect(residencyAllows({ restricted: false }, '')).toBe(true)
    expect(residencyAllows(eu, 'self-hosted')).toBe(true)
    expect(residencyAllows(eu, 'eu-central-1')).toBe(true)
    expect(residencyAllows(eu, 'eu-*')).toBe(true)
    expect(residencyAllows(eu, 'europe-west4')).toBe(false)
    expect(residencyAllows(eu, '')).toBe(false)
    expect(residencyAllows({ restricted: true, regions: ['eu-central-1'] }, 'eu-*')).toBe(false)
  })

  it('accepts the names the server accepts', () => {
    for (const ok of ['a', 'Claude EU', 'x.y-z_1', 'a'.repeat(64)]) expect(AI_CONNECTION_NAME_PATTERN.test(ok), ok).toBe(true)
    for (const bad of ['', ' a', 'a ', '-a', 'a/b', 'a'.repeat(65)]) expect(AI_CONNECTION_NAME_PATTERN.test(bad), bad).toBe(false)
  })
})
