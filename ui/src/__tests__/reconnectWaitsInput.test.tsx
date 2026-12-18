import { useEffect, useState } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { ReconnectWaitsInput } from '@/components/shared/ReconnectWaitsInput'

let stored = ''
function Harness({ initial }: { initial: string }) {
  const [v, setV] = useState(initial)
  // Published after commit, as a harness should, not assigned during render.
  useEffect(() => { stored = v })
  return <ReconnectWaitsInput value={v} onChange={setV} />
}

describe('reconnect waits', () => {
  it('stores the chips as the comma list the server reads', async () => {
    render(<MantineProvider><Harness initial="1s,5s" /></MantineProvider>)
    await userEvent.type(screen.getByRole('combobox'), '30s{enter}')
    expect(stored).toBe('1s,5s,30s')
  })

  // The server skips a wait it cannot read, so a typo would do nothing.
  it('names a wait the server cannot read', () => {
    render(<MantineProvider><Harness initial="1s,5sec" /></MantineProvider>)
    expect(screen.getByText(/Not a duration: 5sec/)).toBeInTheDocument()
  })
})
