import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { vi } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import {
  SendRecordConfig,
  connectionKind,
} from '@/components/workflow/Transformation/configs/enrichment/SendRecordConfig'
import { resolveConfigComponent } from '@/components/workflow/Transformation/configs/registry'

/**
 * The send-and-record step (send_record in pkg/comm/transformer/lookup) sends
 * through a saved panmail or Telegram connection and writes the provider's
 * answer into the record, so a PostgreSQL sink further on can store the
 * message id every later webhook is keyed by.
 */

const sinks: { id: string; name: string; type: string; config: Record<string, string> }[] = [
  { id: 's-mail', name: 'Receipts', type: 'panmail', config: {} },
  { id: 's-wa', name: 'Orders WA', type: 'panmail', config: { channel: 'whatsapp' } },
  { id: 's-tg', name: 'Ops bot', type: 'telegram', config: {} },
  { id: 's-ptg', name: 'Shop bot', type: 'panmail', config: { channel: 'telegram' } },
  { id: 's-pg', name: 'Warehouse', type: 'postgres', config: {} },
]

function renderConfig(config: Record<string, string> = {}, update = vi.fn()) {
  render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <SendRecordConfig config={config} updateNodeConfig={update} nodeId="n1" />
      </QueryClientProvider>
    </MantineProvider>,
  )
  return update
}

describe('the send and record step', () => {
  beforeEach(() => {
    signInAs()
    server.use(http.get('/api/sinks', () => HttpResponse.json({ data: sinks })))
  })

  it('is the form the editor opens for send_record', () => {
    expect(resolveConfigComponent('transformation', 'send_record')).toBe(SendRecordConfig)
  })

  it('names what each connection sends as', () => {
    expect(connectionKind(sinks[0])).toBe('email')
    expect(connectionKind(sinks[1])).toBe('whatsapp')
    expect(connectionKind(sinks[2])).toBe('telegram')
    expect(connectionKind(sinks[3])).toBe('panmail_telegram')
    expect(connectionKind(sinks[4])).toBeNull()
  })

  it('offers only connections that can report an answer, and saves the pick', async () => {
    const update = renderConfig()
    await userEvent.setup().click(await screen.findByPlaceholderText('Pick a connection'))
    expect(await screen.findByRole('option', { name: /orders wa · whatsapp/i, hidden: true })).toBeInTheDocument()
    expect(screen.getByRole('option', { name: /ops bot · telegram/i, hidden: true })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: /warehouse/i, hidden: true })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('option', { name: /ops bot/i, hidden: true }))
    expect(update).toHaveBeenCalledWith('n1', { sinkId: 's-tg' })
  }, 20000)

  it('shows the fields a sink can map, under the chosen field', async () => {
    renderConfig({ sinkId: 's-tg', targetField: 'tg' })
    expect(await screen.findByText('tg.chat_id')).toBeInTheDocument()
    expect(screen.getByText('tg.message_id')).toBeInTheDocument()
  }, 20000)

  it('shows the gateway fields for Telegram through panmail', async () => {
    renderConfig({ sinkId: 's-ptg', targetField: 'tg' })
    expect(await screen.findByText('tg.deliveries')).toBeInTheDocument()
    expect(screen.queryByText('tg.chat_id')).not.toBeInTheDocument()
  }, 20000)
})
