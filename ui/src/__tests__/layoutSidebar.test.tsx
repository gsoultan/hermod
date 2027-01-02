import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { VHostProvider } from '@/context/VHostContext'
import { ConfirmProvider } from '@/components/common/ConfirmProvider'
import { server, signInAs } from '../test/setupTests'
import { Layout } from '@/components/layout/Layout'

let pathname = '/'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to, params: _params, search: _search, ...props }: any) => <a href={to} {...props}>{children}</a>,
  useNavigate: () => () => {},
  useRouterState: () => ({ location: { pathname }, isLoading: false }),
}))

function renderLayout() {
  return render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <ConfirmProvider>
          <VHostProvider>
            <Layout>
              <div>page body</div>
            </Layout>
          </VHostProvider>
        </ConfirmProvider>
      </QueryClientProvider>
    </MantineProvider>,
  )
}

beforeEach(() => {
  pathname = '/'
  signInAs('Administrator', 'gembit')
  server.use(
    http.get('/api/vhosts', () => HttpResponse.json({ data: [{ name: 'prod' }, { name: 'staging' }] })),
    http.get('/api/dashboard/stats', () => HttpResponse.json({})),
    http.get('/api/workflows', () => HttpResponse.json({ data: [], total: 0 })),
    http.get('/api/version', () => HttpResponse.json({ version: 'v1.2.5' })),
    http.get('/api/instance', () => HttpResponse.json({})),
  )
})

describe('the sidebar', () => {
  // The design: five places at the top, Settings on its own at the bottom.
  it('offers the six places and nothing else at the top level, Settings at the bottom', () => {
    renderLayout()
    const nav = screen.getByRole('navigation', { name: 'Main' })
    const labels = within(nav).getAllByRole('link').map((a) => a.textContent?.trim())
    expect(labels).toEqual(['Home', 'Approvals', 'Flows', 'Connections', 'Activity'])
    const bottom = screen.getByRole('navigation', { name: 'Settings and account' })
    expect(within(bottom).getByRole('link', { name: 'Settings' })).toHaveAttribute('href', '/settings')
    expect(screen.queryByText('Main Menu')).not.toBeInTheDocument()
    expect(screen.queryByText('Administration')).not.toBeInTheDocument()
  })

  // The design's top bar: where you are, then Live, the theme and the bell.
  it('has a slim top header with where you are, whether it is live, the theme switch and the bell', async () => {
    pathname = '/connections'
    renderLayout()
    const header = screen.getByRole('banner')
    expect(within(header).getByRole('navigation', { name: 'Breadcrumb' })).toHaveTextContent(/Connections/)
    expect(within(header).getByRole('status')).toHaveTextContent(/Live|Connecting|Reconnecting/)
    expect(within(header).getByRole('button', { name: /Switch to (dark|light) theme/ })).toBeInTheDocument()
    expect(within(header).getByRole('link', { name: /need fixing|Nothing needs fixing/ })).toHaveAttribute('href', '/activity')
    expect(screen.getByRole('button', { name: 'Account menu' })).toBeInTheDocument()
  })

  // The design puts the search box at the top of the sidebar, under the
  // workspace, and says which environment this is under the name.
  it('opens with the workspace and its environment, then search, then the places', async () => {
    server.use(http.get('/api/environments/self', () => HttpResponse.json({ role: 'staging' })))
    renderLayout()
    const sidebar = screen.getByRole('navigation', { name: 'Main' }).closest('nav')!.parentElement!.closest('.hermod-sidebar') as HTMLElement
    expect(await within(sidebar).findByText('Staging')).toBeInTheDocument()
    // An administrator gets there to change it, as the old header badge did.
    expect(within(sidebar).getByRole('link', { name: 'Staging' })).toHaveAttribute('href', '/environments')
    const search = within(sidebar).getByRole('button', { name: /^Search/ })
    const nav = within(sidebar).getByRole('navigation', { name: 'Main' })
    expect(search.compareDocumentPosition(nav) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('lists the open place\'s pages under it in the sidebar, so nothing hides behind a second row of tabs', () => {
    pathname = '/connections'
    renderLayout()
    const nav = screen.getByRole('navigation', { name: 'Main' })
    const pages = within(nav).getByRole('list', { name: 'Connections pages' })
    expect(within(pages).getAllByRole('link').map((a) => a.textContent?.trim())).toEqual(['Sources', 'Sinks', 'Agents', 'AI connections', 'Community'])
    // Home has no pages of its own, so nothing is listed under it.
    expect(within(nav).queryByRole('list', { name: 'Home pages' })).not.toBeInTheDocument()
  })

  it('keeps the virtual host picker and sign out inside the account menu', async () => {
    renderLayout()
    await userEvent.click(screen.getByRole('button', { name: 'Account menu' }))
    expect(await screen.findByText(/gembit · Administrator/)).toBeInTheDocument()
    // Mantine's dropdown stays display:none under jsdom, so query it hidden,
    // as the other menu tests in this suite do.
    expect(screen.getAllByLabelText('Virtual host').length).toBeGreaterThan(0)
    expect(screen.getByRole('menuitem', { name: /My account/, hidden: true })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: /Sign out/, hidden: true })).toBeInTheDocument()
  })

  it('keeps the release tag one click away, in the account menu', async () => {
    renderLayout()
    await userEvent.click(screen.getByRole('button', { name: 'Account menu' }))
    expect(await screen.findByText(/v1\.2\.5/)).toBeInTheDocument()
  })

  it('folds to the icon rail while a flow is open', () => {
    pathname = '/workflows/abc'
    renderLayout()
    const nav = screen.getByRole('navigation', { name: 'Main' })
    expect(within(nav).queryByText('Connections')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Expand sidebar' })).toBeInTheDocument()
  })

  it('stays open on the flows list', () => {
    pathname = '/workflows'
    renderLayout()
    const nav = screen.getByRole('navigation', { name: 'Main' })
    expect(within(nav).getByText('Connections')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Collapse sidebar' })).toBeInTheDocument()
  })

  it('marks the place a retired URL now belongs to', () => {
    pathname = '/sources/new'
    renderLayout()
    const nav = screen.getByRole('navigation', { name: 'Main' })
    const active = within(nav).getAllByRole('link').filter((a) => a.getAttribute('aria-current') === 'page')
    expect(active.map((a) => a.textContent?.trim())).toEqual(['Connections', 'Sources'])
  })

  it('gives phones the same six places as bottom tabs', () => {
    renderLayout()
    const tabs = screen.getByRole('navigation', { name: 'Bottom tabs' })
    expect(within(tabs).getAllByRole('link').map((a) => a.textContent?.trim())).toEqual([
      'Home', 'Approvals', 'Flows', 'Connections', 'Activity', 'Settings',
    ])
  })

  it('counts what waits for you on Approvals, in the sidebar and the bottom tabs', async () => {
    server.use(
      http.get('/api/approvals', () => HttpResponse.json({ data: [], total: 2 })),
      http.get('/api/environments/promotions', () => HttpResponse.json([
        { id: 'p1', peer_id: 'x', from_env: 'Staging', workflow_id: 'w', workflow_name: 'orders', vhost: 'hr', from_version: 1,
          sender: 'ada', start: true, auto_rollback: false, status: 'pending', created_at: '' },
      ])),
      http.get('/api/environments/sent', () => HttpResponse.json([])),
      http.get('/api/environments/links', () => HttpResponse.json([])),
      http.get('/api/environments/rules', () => HttpResponse.json({ approval: 'any_admin', auto_rollback: false, min_soak_minutes: 0 })),
      http.get('/api/environments/vhost-requests', () => HttpResponse.json([])),
    )
    renderLayout()
    const nav = screen.getByRole('navigation', { name: 'Main' })
    expect(await within(nav).findByLabelText('3 waiting for you')).toHaveTextContent('3')
    const tabs = screen.getByRole('navigation', { name: 'Bottom tabs' })
    expect(within(tabs).getByRole('link', { name: 'Approvals, 3 waiting' })).toHaveAttribute('href', '/approvals')
  })
})
