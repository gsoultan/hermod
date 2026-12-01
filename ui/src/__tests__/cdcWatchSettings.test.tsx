import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { server } from '../test/setupTests'
import { CdcWatchSettingsCard } from '@/pages/system/settings/CdcWatchSettingsCard'

function renderIt() {
  return render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
        <CdcWatchSettingsCard />
      </QueryClientProvider>
    </MantineProvider>,
  )
}

describe('CdcWatchSettingsCard', () => {
  it('shows the saved thresholds and saves a change', async () => {
    let saved: unknown
    server.use(
      http.get('/api/cdc-watch/settings', () => HttpResponse.json({ off: false, stale_minutes: 60, warn_gb: 10, interval_minutes: 5 })),
      http.put('/api/cdc-watch/settings', async ({ request }) => { saved = await request.json(); return new HttpResponse(null, { status: 204 }) }),
    )
    renderIt()
    const warn = await screen.findByLabelText('Warn when one reader holds more than (GB)')
    expect(warn).toHaveValue('10')
    expect(screen.getByLabelText('A reader counts as stopped after (minutes)')).toHaveValue('60')
    expect(screen.getByLabelText('Check every (minutes)')).toHaveValue('5')
    expect(screen.getByRole('switch', { name: 'Warn about change logs nobody reads' })).toBeChecked()

    await userEvent.clear(warn)
    await userEvent.type(warn, '25')
    await userEvent.click(screen.getByRole('switch', { name: 'Warn about change logs nobody reads' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save change capture warnings' }))
    await vi.waitFor(() => expect(saved).toEqual({ off: true, stale_minutes: 60, warn_gb: 25, interval_minutes: 5 }))
  })
})
