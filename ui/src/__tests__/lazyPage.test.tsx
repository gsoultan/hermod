import { render, screen } from '@testing-library/react'
import { Suspense } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { lazyPage } from '@/lib/lazyPage'

const Hello = () => <p>hello page</p>

describe('lazyPage', () => {
  // The router preloads on hover, but a plain React.lazy gave it nothing to
  // call, so hovering a link downloaded nothing.
  it('fetches the page code on preload, once, and renders from that same load', async () => {
    const load = vi.fn(async () => ({ Hello }))
    const Page = lazyPage(load, 'Hello')

    Page.preload()
    Page.preload()
    expect(load).toHaveBeenCalledTimes(1)

    render(<Suspense fallback={<p>loading</p>}><Page /></Suspense>)
    expect(await screen.findByText('hello page')).toBeInTheDocument()
    expect(load).toHaveBeenCalledTimes(1)
  })

  it('forgets a failed preload, so the next attempt fetches again', async () => {
    const load = vi.fn()
      .mockRejectedValueOnce(new TypeError('Failed to fetch dynamically imported module'))
      .mockResolvedValue({ Hello })
    const Page = lazyPage(load, 'Hello')

    Page.preload()
    await Promise.resolve()
    await Promise.resolve()
    render(<Suspense fallback={<p>loading</p>}><Page /></Suspense>)
    expect(await screen.findByText('hello page')).toBeInTheDocument()
    expect(load).toHaveBeenCalledTimes(2)
  })
})
