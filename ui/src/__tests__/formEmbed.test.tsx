import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { useEffect, useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { OtherSourceConfig } from '@/components/workflow/Source/OtherSourceConfig'
import { embedOrigin } from '@/components/workflow/Source/FormEmbedSettings'

/**
 * Putting a form on another website. The old snippet pointed at an address
 * that answered 405 and built its frame from the host site's own origin, and
 * any website at all could frame a form. The panel now lists the websites
 * allowed to show it, refuses entries the server would drop, and gives a
 * snippet pinned by the loader's integrity hash.
 */
let latest: Record<string, any> = {}
function Harness({ initial = {} }: { initial?: Record<string, any> }) {
  const [config, setConfig] = useState<Record<string, any>>({ path: '/api/forms/contact', form_title: 'Contact "us"', ...initial })
  useEffect(() => { latest = config })
  return (
    <MantineProvider>
      <OtherSourceConfig sourceType="form" config={config} updateConfig={(k, v) => setConfig((c) => ({ ...c, [k]: v }))} />
    </MantineProvider>
  )
}

const script = 'console.log("embed")'
beforeEach(() => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(script)))
})
afterEach(() => { vi.unstubAllGlobals(); latest = {} })

async function expectedIntegrity() {
  const sum = await crypto.subtle.digest('SHA-384', new TextEncoder().encode(script))
  return 'sha384-' + btoa(String.fromCharCode(...new Uint8Array(sum)))
}

describe('embedding a form on another website', () => {
  it('is off until turned on, and then lists no website', async () => {
    render(<Harness />)
    const toggle = screen.getByRole('switch', { name: /Let other websites show this form/i })
    expect(toggle).not.toBeChecked()
    expect(screen.queryByLabelText(/Allowed websites/i)).not.toBeInTheDocument()
    await userEvent.click(toggle)
    expect(latest.embed).toBe('true')
    expect(screen.getByText(/No website can show this form yet/i)).toBeInTheDocument()
  })

  it('saves the websites as origins, and refuses what the server would drop', async () => {
    render(<Harness initial={{ embed: 'true' }} />)
    const input = screen.getByPlaceholderText('https://www.example.com')
    await userEvent.type(input, 'www.acme.com{enter}')
    await userEvent.type(input, 'https://shop.acme.com/{enter}')
    await userEvent.type(input, 'https://evil.example;script-src{enter}')
    expect(latest.embed_origins).toBe('https://www.acme.com,https://shop.acme.com')
    expect(screen.getByText(/is not a website address/i)).toBeInTheDocument()
  })

  it('accepts only plain origins', () => {
    for (const ok of ['https://acme.com', 'https://*.acme.com', 'https://a.acme.com:8443', 'http://localhost:3000']) {
      expect(embedOrigin(ok), ok).toBe(ok)
    }
    expect(embedOrigin('acme.com')).toBe('https://acme.com')
    for (const bad of ['*', 'https://*', 'http://acme.com', "https://a.com'unsafe-inline'", 'https://a.com/x', 'javascript:alert(1)', 'https://a.com;x']) {
      expect(embedOrigin(bad), bad).toBe('')
    }
  })

  it('gives a snippet for the form, pinned by the loader\'s hash', async () => {
    render(<Harness initial={{ embed: 'true', embed_origins: 'https://www.acme.com' }} />)
    const code = await screen.findByTestId('embed-snippet')
    expect(code.textContent).toContain('data-hermod-form="contact"')
    expect(code.textContent).toContain(`${window.location.origin}/forms/_hermod/embed.js`)
    await waitFor(async () => expect(code.textContent).toContain(`integrity="${await expectedIntegrity()}"`))
    expect(code.textContent).toContain('crossorigin="anonymous"')
    expect(code.textContent).toContain('data-hermod-title="Contact &quot;us&quot;"')
  })

  it('offers the button style, an iframe and WordPress', async () => {
    render(<Harness initial={{ embed: 'true', embed_origins: 'https://www.acme.com' }} />)
    await userEvent.click(screen.getByRole('radio', { name: /Button that opens it/i }))
    expect((await screen.findByTestId('embed-snippet')).textContent).toContain('data-hermod-mode="button"')
    await userEvent.click(screen.getByRole('tab', { name: /iframe only/i }))
    const frame = screen.getByTestId('embed-iframe').textContent ?? ''
    expect(frame).toContain(`src="${window.location.origin}/forms/contact"`)
    expect(frame).toContain('sandbox="allow-forms allow-scripts allow-same-origin allow-popups allow-popups-to-escape-sandbox"')
    await userEvent.click(screen.getByRole('tab', { name: /WordPress/i }))
    expect(screen.getByText(/Custom HTML/i)).toBeInTheDocument()
  })

  it('opens the thank-you page in the whole page or in the frame', async () => {
    render(<Harness initial={{ embed: 'true' }} />)
    await userEvent.click(screen.getByRole('radio', { name: /Inside the frame/i }))
    expect(latest.embed_redirect).toBe('frame')
  })
})

describe('a script posting straight to the form', () => {
  it('is refused unless the owner allows it', async () => {
    render(<Harness />)
    const spam = screen.getByRole('group', { name: /Spam protection/i })
    const toggle = within(spam).getByRole('switch', { name: /Only accept sends from the form itself/i })
    expect(toggle).toBeChecked()
    await userEvent.click(toggle)
    expect(latest.allow_direct_posts).toBe('true')
  })
})
