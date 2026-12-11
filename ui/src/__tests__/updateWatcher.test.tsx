import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, waitFor, act, fireEvent } from '@testing-library/react'
import { MantineProvider } from '@mantine/core'
import { Notifications, notifications } from '@mantine/notifications'
import { UpdateWatcher } from '@/components/layout/UpdateWatcher'
import { setUnsavedWork } from '@/lib/appUpdate'

// A tab left open across an update kept the old UI until a hard refresh.
// The watcher moves it to the new build by itself.
const serving = (build: string) =>
  vi.fn().mockImplementation(async () => new Response(JSON.stringify({ build }), { status: 200 }))

const renderWatcher = (props: Parameters<typeof UpdateWatcher>[0]) =>
  render(
    <MantineProvider>
      <Notifications />
      <UpdateWatcher {...props} />
    </MantineProvider>,
  )

describe('UpdateWatcher', () => {
  const token = Symbol('form')
  afterEach(() => {
    setUnsavedWork(token, false)
    sessionStorage.clear()
    // The notification store outlives a render: a notice left by one test
    // would answer the next test's queries.
    act(() => { notifications.clean() })
  })

  it('reloads into a new build as soon as the tab sees it', async () => {
    const reload = vi.fn()
    renderWatcher({ running: 'b1', fetchImpl: serving('b2'), reload })
    await waitFor(() => expect(reload).toHaveBeenCalledWith('b2'))
  })

  it('does nothing while the build is current', async () => {
    const reload = vi.fn()
    const fetchImpl = serving('b1')
    renderWatcher({ running: 'b1', fetchImpl, reload })
    await waitFor(() => expect(fetchImpl).toHaveBeenCalled())
    expect(reload).not.toHaveBeenCalled()
  })

  it('checks again when the tab comes back into view', async () => {
    const fetchImpl = serving('b1')
    renderWatcher({ running: 'b1', fetchImpl, reload: vi.fn() })
    await waitFor(() => expect(fetchImpl).toHaveBeenCalledTimes(1))
    act(() => { document.dispatchEvent(new Event('visibilitychange')) })
    await waitFor(() => expect(fetchImpl).toHaveBeenCalledTimes(2))
  })

  it('asks instead of reloading over unsaved changes', async () => {
    setUnsavedWork(token, true)
    const reload = vi.fn()
    renderWatcher({ running: 'b1', fetchImpl: serving('b2'), reload })
    expect(await screen.findByText('Hermod was updated')).toBeInTheDocument()
    expect(screen.getByText('Save your changes, then reload to use the new version.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reload' })).toBeInTheDocument()
    expect(reload).not.toHaveBeenCalled()
  })

  // A reload was already tried and the tab still runs the old build: an old
  // service worker keeps answering with its stored page. The tab clears it
  // instead of showing a notice whose Reload only brought the old page back.
  it('clears the old service worker when a reload already failed to move the tab', async () => {
    sessionStorage.setItem('hermod-update-tried-for', 'b2')
    const reload = vi.fn()
    const force = vi.fn()
    renderWatcher({ running: 'b1', fetchImpl: serving('b2'), reload, force })
    await waitFor(() => expect(force).toHaveBeenCalledWith('b2'))
    expect(reload).not.toHaveBeenCalled()
    expect(screen.queryByText('Hermod was updated')).not.toBeInTheDocument()
  })

  it("makes the notice's Reload clear the old service worker, not just reload", async () => {
    setUnsavedWork(token, true)
    const force = vi.fn()
    renderWatcher({ running: 'b1', fetchImpl: serving('b2'), reload: vi.fn(), force })
    fireEvent.click(await screen.findByRole('button', { name: 'Reload' }))
    expect(force).toHaveBeenCalledWith('b2')
  })

  it('stays out of the way under the dev server', async () => {
    const fetchImpl = serving('b2')
    renderWatcher({ running: 'dev', fetchImpl, reload: vi.fn() })
    await new Promise((r) => setTimeout(r, 20))
    expect(fetchImpl).not.toHaveBeenCalled()
  })
})
