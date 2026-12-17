import { fireEvent, render, screen } from '@testing-library/react'
import { MantineProvider } from '@mantine/core'
import { vi } from 'vitest'
import { PlatformTab } from '@/pages/system/settings/PlatformTab'

// Completed form submissions, uploaded files included, used to stay in the
// platform database for good. Settings › Platform now says how long they stay.
function renderTab(overrides: Record<string, any> = {}) {
  const setNotifSettings = vi.fn()
  const saveNotifMutation = { mutate: vi.fn(), isPending: false }
  const notifSettings = { base_url: '', logs_retention_days: 30, form_submission_retention_days: 30, ...overrides }
  const mutation = { mutate: vi.fn(), isPending: false }
  const ctx: any = {
    notifSettings,
    setNotifSettings,
    saveNotifMutation,
    saveMutation: mutation,
    saveStateStoreMutation: mutation,
    saveStorageMutation: mutation,
  }
  render(<MantineProvider><PlatformTab ctx={ctx} /></MantineProvider>)
  return { setNotifSettings, saveNotifMutation, notifSettings }
}

describe('Form submission retention setting', () => {
  it('shows the days completed submissions are kept', () => {
    renderTab({ form_submission_retention_days: 14 })
    expect(screen.getByLabelText('Form Submission Retention (Days)')).toHaveValue('14')
  })

  it('edits the number of days', () => {
    const { setNotifSettings, notifSettings } = renderTab()
    fireEvent.change(screen.getByLabelText('Form Submission Retention (Days)'), { target: { value: '90' } })
    expect(setNotifSettings).toHaveBeenLastCalledWith({ ...notifSettings, form_submission_retention_days: 90 })
  })

  it('saves it with the general settings', () => {
    const { saveNotifMutation, notifSettings } = renderTab({ form_submission_retention_days: 7 })
    fireEvent.click(screen.getByRole('button', { name: 'Save General Settings' }))
    expect(saveNotifMutation.mutate).toHaveBeenCalledWith(notifSettings)
  })
})
