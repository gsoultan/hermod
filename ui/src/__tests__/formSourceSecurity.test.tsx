import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { useEffect, useState } from 'react'
import { describe, expect, it } from 'vitest'
import { OtherSourceConfig } from '@/components/workflow/Source/OtherSourceConfig'

/**
 * The server reads a form's spam and size settings from its config (rate_limit,
 * min_submit_time, bot_protection, turnstile_*, max_submission_mb,
 * redirect_url...), and the form source's screen offered none of them, so
 * every form ran on the defaults and its captcha could not be turned on.
 */
let latest: Record<string, any> = {}
function Harness() {
  const [config, setConfig] = useState<Record<string, any>>({ path: '/api/forms/contact' })
  // Published after commit, as a harness should, not assigned during render.
  useEffect(() => { latest = config })
  return (
    <MantineProvider>
      <OtherSourceConfig sourceType="form" config={config} updateConfig={(k, v) => setConfig((c) => ({ ...c, [k]: v }))} />
    </MantineProvider>
  )
}

describe('a form source', () => {
  it('shows its public link', () => {
    render(<Harness />)
    expect(screen.getByText(/\/forms\/contact/)).toBeInTheDocument()
  })

  it('saves its spam, captcha and size settings under the keys the server reads', async () => {
    render(<Harness />)
    await userEvent.type(screen.getByLabelText(/Sends per visitor per hour/i), '20')
    await userEvent.clear(screen.getByLabelText(/Fastest a person can fill it in/i))
    await userEvent.type(screen.getByLabelText(/Fastest a person can fill it in/i), '3')
    await userEvent.type(screen.getByLabelText(/Turnstile site key/i), 'site')
    await userEvent.type(screen.getByLabelText(/Turnstile secret key/i), 'secret')
    await userEvent.type(screen.getByLabelText(/Largest submission/i), '25')
    await userEvent.type(screen.getByLabelText(/Thank-you message/i), 'Thanks!')
    await userEvent.click(screen.getByRole('switch', { name: /Hidden trap field and time check/i }))
    expect(latest).toMatchObject({
      rate_limit: '20',
      min_submit_time: '3000',
      turnstile_site_key: 'site',
      turnstile_secret: 'secret',
      max_submission_mb: '25',
      success_message: 'Thanks!',
      bot_protection: 'false',
    })
  })
})
