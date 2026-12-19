import { renderHook } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { EMPTY_STATS, type DashboardStats } from '@/hooks/useDashboardStream'
import { changedOnHome, homePoll, HOME_POLL_WHILE_LIVE_MS, useHomeLiveRefresh } from '@/pages/home/liveRefresh'

// Home polled every list on a timer (flows 30s, errors 30s, recent events
// 30s, dead letters 60s) while the status socket was already telling it, every
// five seconds, when flows started, stopped or failed. A change now shows on
// the next frame, and the timers are only a slow safety net while the socket
// is live; when it is down they poll as before.

const frame = (over: Partial<DashboardStats> = {}): DashboardStats => ({ ...EMPTY_STATS, ...over })

describe('changedOnHome', () => {
  it('names nothing for the first frame, or a frame where only traffic moved', () => {
    expect(changedOnHome(null, frame())).toEqual([])
    expect(changedOnHome(frame({ total_processed: 1, throughput: 3 }), frame({ total_processed: 90, throughput: 7 }))).toEqual([])
  })

  it('names the flows when one starts, stops, fails or is added', () => {
    expect(changedOnHome(frame(), frame({ active_workflows: 1 }))).toContain('flows')
    expect(changedOnHome(frame(), frame({ total_workflows: 1 }))).toContain('flows')
    expect(changedOnHome(frame(), frame({ failed_workflows: 1 }))).toContain('flows')
  })

  it('names errors, dead letters and recent events when errors are counted', () => {
    expect(changedOnHome(frame(), frame({ total_errors: 2 }))).toEqual(['errors', 'dead-letters', 'events'])
  })
})

describe('homePoll', () => {
  it('polls as before while the socket is down, and slowly while it is live', () => {
    expect(homePoll('offline', 30_000)).toBe(30_000)
    expect(homePoll('connecting', 30_000)).toBe(30_000)
    expect(homePoll('live', 30_000)).toBe(HOME_POLL_WHILE_LIVE_MS)
  })
})

describe('useHomeLiveRefresh', () => {
  it('refetches what a frame says changed, and nothing else', () => {
    const client = new QueryClient()
    const invalidate = vi.spyOn(client, 'invalidateQueries')
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>

    const { rerender } = renderHook(({ stats }) => useHomeLiveRefresh('default', stats), {
      wrapper,
      initialProps: { stats: frame({ total_processed: 5 }) },
    })
    expect(invalidate).not.toHaveBeenCalled()

    rerender({ stats: frame({ total_processed: 50 }) })
    expect(invalidate).not.toHaveBeenCalled()

    rerender({ stats: frame({ total_processed: 50, active_workflows: 1 }) })
    expect(invalidate.mock.calls.map((c) => c[0]?.queryKey)).toEqual([['workflows', 'home', 'default']])
  })

  it('does not count the first frame against the placeholder shown before it', () => {
    const client = new QueryClient()
    const invalidate = vi.spyOn(client, 'invalidateQueries')
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>
    const { rerender } = renderHook(({ stats }) => useHomeLiveRefresh('default', stats), {
      wrapper,
      initialProps: { stats: EMPTY_STATS },
    })
    rerender({ stats: frame({ active_workflows: 3, total_workflows: 4, total_errors: 9 }) })
    expect(invalidate).not.toHaveBeenCalled()
  })
})
