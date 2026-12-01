import { renderHook } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import type { ReactNode } from 'react'
import { describe, expect, it } from 'vitest'
import { server, signInAs, signOut } from '../test/setupTests'
import { useErrorsNeedingYou } from '@/lib/workflowErrors'

// The sidebar asks for the count on every page, the sign-in page included. A
// request made before anyone signed in answers 401, and a 401 sends the app
// back to the sign-in page, which asked again: the page never settled and
// nobody could sign in (CI's browser suites, Dec 2026).

function wrapper({ children }: { children: ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>
}

describe('the errors count', () => {
  it('asks nothing before anyone has signed in', async () => {
    let asked = 0
    server.use(http.get('/api/workflow-errors', () => { asked++; return HttpResponse.json({ data: [], open: 0 }) }))
    signOut()
    renderHook(() => useErrorsNeedingYou('all'), { wrapper })
    await new Promise((r) => setTimeout(r, 50))
    expect(asked).toBe(0)
  })

  it('asks once someone has', async () => {
    let asked = 0
    server.use(http.get('/api/workflow-errors', () => { asked++; return HttpResponse.json({ data: [], open: 0 }) }))
    signInAs('Viewer')
    renderHook(() => useErrorsNeedingYou('all'), { wrapper })
    await new Promise((r) => setTimeout(r, 50))
    expect(asked).toBe(1)
  })
})
