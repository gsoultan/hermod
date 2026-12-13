import { fireEvent, render, screen } from '@testing-library/react'
import { MantineProvider } from '@mantine/core'
import { describe, it, expect, vi } from 'vitest'
import { PanmailSinkConfig } from '@/components/workflow/Sink/PanmailSinkConfig'
import { missingConnectionFields } from '@/lib/connectorRequirements'

const ui = (config: Record<string, string>, updateConfig = vi.fn()) => {
  render(
    <MantineProvider>
      <PanmailSinkConfig config={config} updateConfig={updateConfig} />
    </MantineProvider>,
  )
  return updateConfig
}

const gatewayOnly = { base_url: 'https://mail.example.com', api_key: 'key-123', provider_id: 'p-1' }

/**
 * The panmail sink sends email, FCM push or WhatsApp through one gateway
 * (`pkg/comm/sink/panmail`, Config.Channel). A blank channel is email, so every
 * sink saved before channels existed opens exactly as it did.
 */
describe('the panmail channel picker', () => {
  it('opens a sink with no channel as email', () => {
    ui(gatewayOnly)
    expect(screen.getByRole('radio', { name: /email/i })).toBeChecked()
    expect(screen.getByLabelText(/^from/i)).toBeInTheDocument()
    expect(screen.queryByLabelText(/device tokens/i)).not.toBeInTheDocument()
  })

  it('writes the channel the user picks', () => {
    const update = ui(gatewayOnly)
    fireEvent.click(screen.getByRole('radio', { name: /push/i }))
    expect(update).toHaveBeenCalledWith('channel', 'push')
    fireEvent.click(screen.getByRole('radio', { name: /whatsapp/i }))
    expect(update).toHaveBeenCalledWith('channel', 'whatsapp')
  })
})

describe('the push channel', () => {
  it('asks for a target, a title and a body instead of mail fields', () => {
    ui({ ...gatewayOnly, channel: 'push' })
    expect(screen.getByLabelText(/device tokens/i)).toBeInTheDocument()
    expect(screen.getByLabelText(/^title/i)).toBeInTheDocument()
    expect(screen.getByLabelText(/^body/i)).toBeInTheDocument()
    expect(screen.queryByLabelText(/^from/i)).not.toBeInTheDocument()
    expect(screen.queryByLabelText(/^subject/i)).not.toBeInTheDocument()
  })

  // FCM takes exactly one target; the sink refuses two at save. Switching the
  // target clears the one left behind, so the form cannot produce that.
  it('clears the old target when another is picked', () => {
    const update = ui({ ...gatewayOnly, channel: 'push', push_tokens: '{{.token}}' })
    fireEvent.click(screen.getByRole('radio', { name: /^topic/i }))
    expect(update).toHaveBeenCalledWith('push_tokens', '')
    expect(screen.getByLabelText(/^topic name/i)).toBeInTheDocument()
  })

  it('opens on the target the saved sink has', () => {
    ui({ ...gatewayOnly, channel: 'push', push_condition: "'a' in topics" })
    expect(screen.getByRole('radio', { name: /^condition/i })).toBeChecked()
  })

  it('writes the data as JSON', () => {
    const update = ui({ ...gatewayOnly, channel: 'push' })
    fireEvent.change(screen.getByLabelText(/^app data/i), { target: { value: '{"order":"{{.id}}"}' } })
    expect(update).toHaveBeenCalledWith('push_data_json', '{"order":"{{.id}}"}')
  })

  it('says when the data is not a JSON object', () => {
    ui({ ...gatewayOnly, channel: 'push', push_data_json: '["a"]' })
    expect(screen.getByText(/must be a json object/i)).toBeInTheDocument()
  })
})

describe('the WhatsApp channel', () => {
  it('asks for a template, numbers and the values', () => {
    ui({ ...gatewayOnly, channel: 'whatsapp' })
    expect(screen.getByLabelText(/^template id/i)).toBeInTheDocument()
    expect(screen.getByLabelText(/^numbers/i)).toBeInTheDocument()
    expect(screen.getByLabelText(/^template values/i)).toBeInTheDocument()
    expect(screen.queryByLabelText(/^from/i)).not.toBeInTheDocument()
  })

  it('writes one value per line', () => {
    const update = ui({ ...gatewayOnly, channel: 'whatsapp' })
    fireEvent.change(screen.getByLabelText(/^template values/i), { target: { value: '{{.name}}\n{{.total}}' } })
    expect(update).toHaveBeenCalledWith('whatsapp_values', '{{.name}}\n{{.total}}')
  })

  it('numbers the values the way the template does', () => {
    ui({ ...gatewayOnly, channel: 'whatsapp', whatsapp_values: '{{.name}}\n{{.total}}' })
    expect(screen.getByText('{{1}}')).toBeInTheDocument()
    expect(screen.getByText('{{2}}')).toBeInTheDocument()
  })

  it('asks for the header link only for a media header', () => {
    ui({ ...gatewayOnly, channel: 'whatsapp' })
    expect(screen.queryByLabelText(/^header media url/i)).not.toBeInTheDocument()
  })

  it('offers the header link once the header is a document', () => {
    ui({ ...gatewayOnly, channel: 'whatsapp', whatsapp_header_format: 'DOCUMENT' })
    expect(screen.getByLabelText(/^header media url/i)).toBeInTheDocument()
    expect(screen.getByLabelText(/^file name/i)).toBeInTheDocument()
  })
})

describe('what the wizard requires per channel', () => {
  it('still requires from and to for email', () => {
    expect(missingConnectionFields('sink', 'panmail', gatewayOnly)).toEqual(['From', 'To'])
  })

  it('requires one push target and no mail fields', () => {
    expect(missingConnectionFields('sink', 'panmail', { ...gatewayOnly, channel: 'push' })).toEqual([
      'Device tokens, topic or condition',
    ])
    expect(
      missingConnectionFields('sink', 'panmail', { ...gatewayOnly, channel: 'push', push_topic: 'news' }),
    ).toEqual([])
  })

  it('requires a template and numbers for WhatsApp', () => {
    expect(missingConnectionFields('sink', 'panmail', { ...gatewayOnly, channel: 'whatsapp' })).toEqual([
      'Template ID',
      'Numbers',
    ])
  })
})
