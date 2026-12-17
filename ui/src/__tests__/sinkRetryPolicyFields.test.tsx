import { useEffect, useState } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { RetryPolicyFields } from '@/components/workflow/Sink/RetryPolicyFields'

let saved: { max_retries?: string; retry_interval?: string } = {}

function Harness({ initial }: { initial: { max_retries?: string; retry_interval?: string } }) {
  const [cfg, setCfg] = useState(initial)
  // Published after commit, as a harness should, not assigned during render.
  useEffect(() => { saved = cfg })
  return (
    <RetryPolicyFields
      maxRetries={cfg.max_retries}
      retryInterval={cfg.retry_interval}
      onChangeMaxRetries={(v) => setCfg((c) => ({ ...c, max_retries: v }))}
      onChangeRetryInterval={(v) => setCfg((c) => ({ ...c, retry_interval: v }))}
    />
  )
}

const renderIt = (initial = {}) => render(<MantineProvider><Harness initial={initial} /></MantineProvider>)

describe('a sink retry settings', () => {
  // Every new sink used to save 3 tries and a 1 s wait of its own, so the
  // workflow's retry settings never reached any sink.
  it("a new sink uses the workflow's", () => {
    renderIt()
    expect(screen.getByRole('switch', { name: /Use the workflow/ })).toBeChecked()
    expect(screen.queryByLabelText('Tries per message')).toBeNull()
  })

  it('a sink can keep its own, and give them back', async () => {
    renderIt()
    const sw = screen.getByRole('switch', { name: /Use the workflow/ })
    await userEvent.click(sw)
    expect(saved).toEqual({ max_retries: '3', retry_interval: '1s' })
    expect(screen.getByLabelText('Tries per message')).toBeInTheDocument()
    await userEvent.click(sw)
    expect(saved).toEqual({ max_retries: '', retry_interval: '' })
  })

  it('a sink saved with its own shows them', () => {
    renderIt({ max_retries: '5', retry_interval: '2s' })
    expect(screen.getByRole('switch', { name: /Use the workflow/ })).not.toBeChecked()
    expect(screen.getByLabelText('Tries per message')).toHaveValue('5')
  })
})
