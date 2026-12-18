import {
  createRootRouteWithContext,
  createRoute,
  createRouter,
  Outlet,
  redirect,
  useNavigate,
} from '@tanstack/react-router'
import { ChunkLoadFailed } from './components/layout/ChunkLoadFailed'
import { isChunkLoadError } from './lib/appUpdate'
const SourcesPage = lazyPage(() => import('./pages/sources/SourcesPage'), 'SourcesPage')
const AddSourcePage = lazyPage(() => import('./pages/sources/AddSourcePage'), 'AddSourcePage')
const EditSourcePage = lazyPage(() => import('./pages/sources/EditSourcePage'), 'EditSourcePage')
const SinksPage = lazyPage(() => import('./pages/sinks/SinksPage'), 'SinksPage')
const AddSinkPage = lazyPage(() => import('./pages/sinks/AddSinkPage'), 'AddSinkPage')
const EditSinkPage = lazyPage(() => import('./pages/sinks/EditSinkPage'), 'EditSinkPage')
const AgentDetailPage = lazyPage(() => import('./pages/agents/AgentDetailPage'), 'AgentDetailPage')
const ClockPage = lazyPage(() => import('./pages/agents/ClockPage'), 'ClockPage')
const UsersPage = lazyPage(() => import('./pages/admin/UsersPage'), 'UsersPage')
const ProfilePage = lazyPage(() => import('./pages/system/ProfilePage'), 'ProfilePage')
const AboutPage = lazyPage(() => import('./pages/system/AboutPage'), 'AboutPage')
const UpdatesPage = lazyPage(() => import('./pages/system/UpdatesPage'), 'UpdatesPage')
const AddUserPage = lazyPage(() => import('./pages/admin/AddUserPage'), 'AddUserPage')
const EditUserPage = lazyPage(() => import('./pages/admin/EditUserPage'), 'EditUserPage')
const VHostsPage = lazyPage(() => import('./pages/admin/VHostsPage'), 'VHostsPage')
const AddVHostPage = lazyPage(() => import('./pages/admin/AddVHostPage'), 'AddVHostPage')
const EditVHostPage = lazyPage(() => import('./pages/admin/EditVHostPage'), 'EditVHostPage')
const WorkersPage = lazyPage(() => import('./pages/admin/WorkersPage'), 'WorkersPage')
const AddWorkerPage = lazyPage(() => import('./pages/admin/AddWorkerPage'), 'AddWorkerPage')
const EditWorkerPage = lazyPage(() => import('./pages/admin/EditWorkerPage'), 'EditWorkerPage')
const SetupPage = lazyPage(() => import('./pages/system/SetupPage'), 'SetupPage')
const LoginPage = lazyPage(() => import('./pages/auth/LoginPage'), 'LoginPage')
const ForgotPasswordPage = lazyPage(() => import('./pages/auth/ForgotPasswordPage'), 'ForgotPasswordPage')
const ErrorPage = lazyPage(() => import('./pages/system/ErrorPage'), 'ErrorPage')
const NotFoundPage = lazyPage(() => import('./pages/system/NotFoundPage'), 'NotFoundPage')
const Layout = lazyPage(() => import('./components/layout/Layout'), 'Layout')
import { Center, Loader } from '@mantine/core'
import { apiFetch } from './api'
import { ensureSession, getSessionRole } from './auth/session'
import { legacyRedirect } from './components/layout/nav'
import { Suspense } from "react"
import { lazyPage } from './lib/lazyPage'
import { loadAppStyles, rendersWithoutAppStyles } from './lib/appStyles'
import { WithAppStyles } from './components/layout/WithAppStyles'
import { queryClient as appQueryClient } from './lib/queryClient'
import type { QueryClient } from '@tanstack/react-query'
import { homeWorkflowsQuery, selectedVHostNow, workflowQuery, workflowsListQuery } from './lib/pageQueries'
// Lazy-load remaining pages to comply with bundle-size & lazy-loading guidelines
const SettingsPage = lazyPage(() => import('./pages/system/SettingsPage'), 'SettingsPage')
const LogsPage = lazyPage(() => import('./pages/monitoring/LogsPage'), 'LogsPage')
const SchemasPage = lazyPage(() => import('./pages/system/SchemasPage'), 'SchemasPage')
const SecretsPage = lazyPage(() => import('./pages/secrets/SecretsPage'), 'SecretsPage')
const ModelsPage = lazyPage(() => import('./pages/ml/ModelsPage'), 'ModelsPage')
const AIBudgetPage = lazyPage(() => import('./pages/ai/AIBudgetPage'), 'AIBudgetPage')
const AuditLogsPage = lazyPage(() => import('./pages/monitoring/AuditLogsPage'), 'AuditLogsPage')
const LineagePage = lazyPage(() => import('./pages/monitoring/LineagePage'), 'LineagePage')
const GlobalHealthPage = lazyPage(() => import('./pages/monitoring/GlobalHealthPage'), 'default')
const CommunityMarketplace = lazyPage(() => import('./pages/Marketplace/CommunityMarketplace'), 'CommunityMarketplace')
const WorkflowDetailPage = lazyPage(() => import('./pages/workflows/WorkflowDetailPage'), 'WorkflowDetailPage')
const HomePage = lazyPage(() => import('./pages/home/HomePage'), 'HomePage')
const WorkflowEditorPage = lazyPage(() => import('./pages/workflows/WorkflowEditorPage'), 'default')
const WorkflowsPage = lazyPage(() => import('./pages/workflows/WorkflowsPage'), 'default')
const CompliancePage = lazyPage(() => import('./pages/monitoring/ComplianceDashboard'), 'ComplianceDashboard')
const DeadLettersPage = lazyPage(() => import('./pages/monitoring/DeadLettersPage'), 'DeadLettersPage')
const EnvironmentsPage = lazyPage(() => import('./pages/environments/EnvironmentsPage'), 'EnvironmentsPage')
const AcceptLinkPage = lazyPage(() => import('./pages/environments/AcceptLinkPage'), 'AcceptLinkPage')
const ConnectionsPage = lazyPage(() => import('./pages/hubs/ConnectionsPage'), 'ConnectionsPage')
const ActivityPage = lazyPage(() => import('./pages/hubs/ActivityPage'), 'ActivityPage')
const DeveloperPage = lazyPage(() => import('./pages/hubs/DeveloperPage'), 'DeveloperPage')
const SettingsHubPage = lazyPage(() => import('./pages/hubs/SettingsHubPage'), 'SettingsHubPage')
const ApprovalsHubPage = lazyPage(() => import('./pages/approvals/ApprovalsHubPage'), 'ApprovalsHubPage')
interface RouterContext {
  /** The cache the pages read, which route loaders prefetch into. */
  queryClient: QueryClient
  configStatus?: {
    configured: boolean
    user_setup: boolean
  }
}

// Simple cache for config status to avoid fetching on every navigation
const CONFIG_STATUS_CACHE_KEY = 'hermod_config_status_cache_v1'
const CONFIG_STATUS_TTL_MS = 30_000

async function getCachedConfigStatus() {
  try {
    const raw = sessionStorage.getItem(CONFIG_STATUS_CACHE_KEY)
    if (raw) {
      const cached = JSON.parse(raw) as { ts: number; data: { configured: boolean; user_setup: boolean } }
      if (cached && Date.now() - cached.ts < CONFIG_STATUS_TTL_MS) {
        return cached.data
      }
    }
  } catch {}

  const res = await apiFetch('/api/config/status')
  if (!res.ok) throw new Error('Failed to fetch config status')
  const data = await res.json()
  try {
    sessionStorage.setItem(CONFIG_STATUS_CACHE_KEY, JSON.stringify({ ts: Date.now(), data }))
  } catch {}
  return data
}

/**
 * A retired top-level page answers at its old URL and sends the visitor to
 * the hub that holds it now, keeping whatever else was in the query string
 * (a workflow_id on /logs, for one).
 */
const retired = (pathname: string) => ({ search }: { search: Record<string, unknown> }) => {
  const target = legacyRedirect(pathname)
  if (!target) return
  throw redirect({ to: target.to, search: { ...search, ...target.search } } as any)
}

/** Hubs carry their open tab in the query string and pass everything else through. */
const hubSearch = (search: Record<string, unknown>): Record<string, unknown> & { tab?: string } => search as any

/** Who may see the page, and whether setup is done: the root route's checks. */
async function rootGate(location: any) {
  // Skip checks on public/setup pages to avoid loops
  if (location.pathname === '/setup' || location.pathname === '/login' || location.pathname === '/forgot-password') {
    return
  }

  try {
    // Resolve who is logged in before anything renders. This is the only
    // place the session is hydrated, which is what lets getSessionRole() stay
    // synchronous at its call sites.
    //
    // It replaces a localStorage check. That was cheaper — no network — but
    // it only worked because a copy of the session token was sitting in
    // storage for JavaScript to find, which is exactly what had to go. The
    // request is made once and shared; /api/me answers from the cookie.
    //
    // Start both gates together, but decide in order.
    //
    // Awaited one after the other these made a cold navigation two serial
    // round-trips with nothing painted in between. Awaiting them *together* is
    // wrong in the other direction: a logged-out user would wait on a config
    // answer the redirect below is about to discard, and a failing config
    // request would reach the error boundary before the login redirect fired.
    //
    // So issue both, then await only what each decision actually needs.
    const sessionPromise = ensureSession()
    const configPromise = getCachedConfigStatus()
    // Mark the rejection handled up front: if the session gate redirects, this
    // promise is never awaited and would otherwise surface as an unhandled
    // rejection. Awaiting it below still rethrows.
    configPromise.catch(() => {})

    const user = await sessionPromise
    if (!user) {
      throw redirect({
        to: '/login',
        search: {
          redirect: location.pathname,
        },
      })
    }

    const data = await configPromise
    if (!data.configured || !data.user_setup) {
      throw redirect({
        to: '/setup',
        search: {
          isConfigured: data.configured,
        }
      })
    }

    return { configStatus: data }
  } catch (error) {
    if (error instanceof Error && error.message === 'Failed to fetch config status') {
      // Allow error boundary to handle; nothing special here
    }
    throw error
  }
}

const rootRoute = createRootRouteWithContext<RouterContext>()({
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader /></Center>}>
      <Layout>
        <Outlet />
      </Layout>
    </Suspense>
  ),
  errorComponent: ({ error, reset }) => {
    // For 401 Unauthorized, apiFetch already handles redirect
    if (error instanceof Error && error.message === 'Unauthorized') {
      return null;
    }
    if (isChunkLoadError(error)) return <ChunkLoadFailed />;
    
    return (
      <Suspense fallback={<Center h="100vh"><Loader /></Center>}>
        <WithAppStyles>
          <Layout>
            <ErrorPage error={error} reset={reset} />
          </Layout>
        </WithAppStyles>
      </Suspense>
    );
  },
  beforeLoad: async ({ location }: { location: any }) => {
    // Every page but the sign-in ones renders with Mantine's whole stylesheet,
    // so it loads alongside the checks and the page waits for both.
    const styles = rendersWithoutAppStyles(location.pathname) ? null : loadAppStyles()
    styles?.catch(() => {})
    const result = await rootGate(location)
    if (styles) await styles
    return result
  },
})

const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/',
  // On hover, focus or navigation: start fetching the page's code and its main data.
  loader: ({ context }) => {
    HomePage.preload()
    void context.queryClient.prefetchQuery(homeWorkflowsQuery(selectedVHostNow()))
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <HomePage />
    </Suspense>
  ),
})

const sourcesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/sources',
})

const sourcesIndexRoute = createRoute({
  getParentRoute: () => sourcesRoute,
  path: '/',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    SourcesPage.preload()
  },
  beforeLoad: retired('/sources'),
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <SourcesPage />
    </Suspense>
  ),
})

const addSourceRoute = createRoute({
  getParentRoute: () => sourcesRoute,
  path: 'new',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    AddSourcePage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <AddSourcePage />
    </Suspense>
  ),
})

const editSourceRoute = createRoute({
  getParentRoute: () => sourcesRoute,
  path: '$sourceId/edit',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    EditSourcePage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <EditSourcePage />
    </Suspense>
  ),
})

// One hermod-agent: its machine, the devices it found and the ones claimed.
// Its list is the Agents tab of Connections.
const agentRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/agents/$agentId',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    AgentDetailPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <AgentDetailPage />
    </Suspense>
  ),
})

// A ZKTeco clock claimed on an agent: its status and latest punches.
const clockRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/agents/$agentId/devices/$deviceId',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    ClockPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <ClockPage />
    </Suspense>
  ),
})

const sinksRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/sinks',
})

const sinksIndexRoute = createRoute({
  getParentRoute: () => sinksRoute,
  path: '/',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    SinksPage.preload()
  },
  beforeLoad: retired('/sinks'),
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <SinksPage />
    </Suspense>
  ),
})

const addSinkRoute = createRoute({
  getParentRoute: () => sinksRoute,
  path: 'new',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    AddSinkPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <AddSinkPage />
    </Suspense>
  ),
})

const editSinkRoute = createRoute({
  getParentRoute: () => sinksRoute,
  path: '$sinkId/edit',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    EditSinkPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <EditSinkPage />
    </Suspense>
  ),
})

const vhostsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/vhosts',
  beforeLoad: () => {
    if (getSessionRole() !== 'Administrator') {
      throw redirect({ to: '/' })
    }
  }
})

const vhostsIndexRoute = createRoute({
  getParentRoute: () => vhostsRoute,
  path: '/',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    VHostsPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <VHostsPage />
    </Suspense>
  ),
})

const addVHostRoute = createRoute({
  getParentRoute: () => vhostsRoute,
  path: 'new',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    AddVHostPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <AddVHostPage />
    </Suspense>
  ),
})

const editVHostRoute = createRoute({
  getParentRoute: () => vhostsRoute,
  path: '$vhostId/edit',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    EditVHostPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <EditVHostPage />
    </Suspense>
  ),
})

const workersRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/workers',
  beforeLoad: () => {
    if (getSessionRole() !== 'Administrator') {
      throw redirect({ to: '/' })
    }
  }
})

const workersIndexRoute = createRoute({
  getParentRoute: () => workersRoute,
  path: '/',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    WorkersPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <WorkersPage />
    </Suspense>
  ),
})

const addWorkerRoute = createRoute({
  getParentRoute: () => workersRoute,
  path: 'new',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    AddWorkerPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <AddWorkerPage />
    </Suspense>
  ),
})

const editWorkerRoute = createRoute({
  getParentRoute: () => workersRoute,
  path: '$workerId/edit',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    EditWorkerPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <EditWorkerPage />
    </Suspense>
  ),
})


const workflowsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/workflows',
  // On hover, focus or navigation: start fetching the page's code and its main data.
  loader: ({ context }) => {
    WorkflowsPage.preload()
    void context.queryClient.prefetchQuery(workflowsListQuery(1, '', selectedVHostNow(), 'all'))
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <WorkflowsPage />
    </Suspense>
  )
})

const workflowDetailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/workflows/$id',
  // On hover, focus or navigation: start fetching the page's code and its main data.
  loader: ({ context, params }) => {
    WorkflowDetailPage.preload()
    void context.queryClient.prefetchQuery(workflowQuery(params.id))
  },
  validateSearch: hubSearch,
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <WorkflowDetailPage />
    </Suspense>
  ),
})

const workflowEditorRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/workflows/$id/edit',
  // On hover, focus or navigation: start fetching the page's code and its main data.
  loader: ({ context, params }) => {
    WorkflowEditorPage.preload()
    void context.queryClient.prefetchQuery(workflowQuery(params.id))
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <WorkflowEditorPage />
    </Suspense>
  ),
})

const addWorkflowRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/workflows/new',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    WorkflowEditorPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <WorkflowEditorPage />
    </Suspense>
  ),
})

const usersRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/users',
  beforeLoad: () => {
    if (getSessionRole() !== 'Administrator') {
      throw redirect({ to: '/' })
    }
  }
})

const usersIndexRoute = createRoute({
  getParentRoute: () => usersRoute,
  path: '/',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    UsersPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <UsersPage />
    </Suspense>
  ),
})

const addUserRoute = createRoute({
  getParentRoute: () => usersRoute,
  path: 'new',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    AddUserPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <AddUserPage />
    </Suspense>
  ),
})

const editUserRoute = createRoute({
  getParentRoute: () => usersRoute,
  path: '$userId/edit',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    EditUserPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <EditUserPage />
    </Suspense>
  ),
})

const aboutRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/about',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    AboutPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <AboutPage />
    </Suspense>
  ),
})

const updatesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/updates',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    UpdatesPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <UpdatesPage />
    </Suspense>
  ),
})

const profileRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/profile',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    ProfilePage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <ProfilePage />
    </Suspense>
  ),
})

// Settings is a list for everyone; the platform tabs behind it (?tab=...) are
// for Administrators, as the old Settings page was. A non-administrator who
// follows such a link lands on the list rather than being bounced to Home.
const SettingsRoutePage = () => {
  const { tab } = settingsRoute.useSearch()
  const showPlatform = Boolean(tab) && getSessionRole() === 'Administrator'
  return (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      {showPlatform ? <SettingsPage /> : <SettingsHubPage />}
    </Suspense>
  )
}

const settingsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/settings',
  validateSearch: hubSearch,
  // On hover, focus or navigation: start fetching the code of the page the
  // link leads to (the list, or a platform tab for an administrator).
  loader: ({ location }) => {
    const tab = (location.search as { tab?: string }).tab
    if (tab && getSessionRole() === 'Administrator') SettingsPage.preload()
    else SettingsHubPage.preload()
  },
  // Environments was a tab of the workspace; it is a page of its own now.
  beforeLoad: ({ search }) => {
    if ((search as { tab?: string }).tab === 'environments') throw redirect({ to: '/environments', search: { tab: 'setup' } as never })
  },
  component: SettingsRoutePage,
})

const connectionsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/connections',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    ConnectionsPage.preload()
  },
  validateSearch: hubSearch,
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <ConnectionsPage />
    </Suspense>
  ),
})

const activityRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/activity',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    ActivityPage.preload()
  },
  validateSearch: hubSearch,
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <ActivityPage />
    </Suspense>
  ),
})

const developerRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/developer',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    DeveloperPage.preload()
  },
  validateSearch: hubSearch,
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <DeveloperPage />
    </Suspense>
  ),
})

const logsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/logs',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    LogsPage.preload()
  },
  beforeLoad: retired('/logs'),
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <LogsPage />
    </Suspense>
  ),
  validateSearch: (search: Record<string, unknown>): { workflow_id?: string } => {
    return {
      workflow_id: (search.workflow_id as string) || undefined,
    }
  },
})

const schemasRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/schemas',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    SchemasPage.preload()
  },
  beforeLoad: retired('/schemas'),
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader /></Center>}>
      <SchemasPage />
    </Suspense>
  ),
})

// A vhost's secrets are managed by Administrators and by Editors who have the
// vhost; the API refuses everyone else, and so does the route.
const secretsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/secrets',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    SecretsPage.preload()
  },
  beforeLoad: (args: any) => {
    const role = getSessionRole()
    if (role !== 'Administrator' && role !== 'Editor') {
      throw redirect({ to: '/' })
    }
    retired('/secrets')(args)
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader /></Center>}>
      <SecretsPage />
    </Suspense>
  ),
})

// A vhost's models are managed by Administrators and by Editors who have the
// vhost, as its secrets are; the API lets a Viewer read them, not change them.
const modelsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/ml/models',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    ModelsPage.preload()
  },
  beforeLoad: (args: any) => {
    const role = getSessionRole()
    if (role !== 'Administrator' && role !== 'Editor') {
      throw redirect({ to: '/' })
    }
    retired('/ml/models')(args)
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader /></Center>}>
      <ModelsPage />
    </Suspense>
  ),
})

// Every role may read a vhost's AI budget; the page leaves only Editors and
// Administrators able to change it, as the API does.
const aiBudgetRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/ai/budget',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    AIBudgetPage.preload()
  },
  beforeLoad: retired('/ai/budget'),
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader /></Center>}>
      <AIBudgetPage />
    </Suspense>
  ),
})

const auditLogsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/audit-logs',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    AuditLogsPage.preload()
  },
  beforeLoad: (args: any) => {
    if (getSessionRole() !== 'Administrator') {
      throw redirect({ to: '/' })
    }
    retired('/audit-logs')(args)
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <AuditLogsPage />
    </Suspense>
  ),
})

const lineageRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/lineage',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    LineagePage.preload()
  },
  beforeLoad: retired('/lineage'),
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <LineagePage />
    </Suspense>
  ),
})

const healthRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/health',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    GlobalHealthPage.preload()
  },
  beforeLoad: retired('/health'),
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <GlobalHealthPage />
    </Suspense>
  ),
})

const complianceRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/compliance',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    CompliancePage.preload()
  },
  beforeLoad: retired('/compliance'),
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <CompliancePage />
    </Suspense>
  ),
})

const marketplaceRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/marketplace',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    CommunityMarketplace.preload()
  },
  beforeLoad: retired('/marketplace'),
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <CommunityMarketplace />
    </Suspense>
  ),
})

const approvalsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/approvals',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    ApprovalsHubPage.preload()
  },
  validateSearch: hubSearch,
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <ApprovalsHubPage />
    </Suspense>
  ),
})

const environmentsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/environments',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    EnvironmentsPage.preload()
  },
  validateSearch: hubSearch,
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <EnvironmentsPage />
    </Suspense>
  ),
})

// The page's old address, kept for bookmarks.
const promotionsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/promotions',
  beforeLoad: () => {
    throw redirect({ to: '/environments' })
  },
})

// Opened in a popup by another instance's Connect dialog; $from is its
// origin and $vhost the vhost here its workflows land in. An older instance
// opens it without the vhost.
const acceptLinkComponent = () => (
  <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
    <AcceptLinkPage />
  </Suspense>
)
const acceptLinkRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/environments/accept/$from',
  loader: () => AcceptLinkPage.preload(),
  component: acceptLinkComponent,
})
const acceptLinkVHostRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/environments/accept/$from/$vhost',
  loader: () => AcceptLinkPage.preload(),
  component: acceptLinkComponent,
})

const deadLettersRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/dead-letters',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    DeadLettersPage.preload()
  },
  beforeLoad: retired('/dead-letters'),
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <DeadLettersPage />
    </Suspense>
  ),
})

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    LoginPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <LoginPage />
    </Suspense>
  ),
  validateSearch: (search: Record<string, unknown>) => {
    return {
      redirect: (search.redirect as string) || '/',
    }
  },
  beforeLoad: async () => {
    // Bounce an already-authenticated visitor away from the login form. This
    // used to look for a token in localStorage; the session now lives only in
    // the HttpOnly cookie, so the server has to be asked.
    if (await ensureSession()) {
      throw redirect({
        to: '/',
      })
    }
  },
})

const forgotPasswordRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/forgot-password',
  // On hover, focus or navigation: start fetching the page's code.
  loader: () => {
    ForgotPasswordPage.preload()
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <ForgotPasswordPage />
    </Suspense>
  ),
})

function SetupRouteComponent() {
  const navigate = useNavigate()
  
  return (
    <SetupPage
      onConfigured={() => {
        navigate({ to: '/' })
      }}
    />
  )
}

const setupRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/setup',
  loader: () => SetupPage.preload(),
  beforeLoad: async () => {
    const data = await getCachedConfigStatus()
    if (data.configured && data.user_setup) {
      throw redirect({
        to: '/',
      })
    }
  },
  component: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <SetupRouteComponent />
    </Suspense>
  ),
})

const routeTree = rootRoute.addChildren([
  indexRoute,
  sourcesRoute.addChildren([
    sourcesIndexRoute,
    addSourceRoute,
    editSourceRoute,
  ]),
  agentRoute,
  clockRoute,
  sinksRoute.addChildren([
    sinksIndexRoute,
    addSinkRoute,
    editSinkRoute,
  ]),
  vhostsRoute.addChildren([
    vhostsIndexRoute,
    addVHostRoute,
    editVHostRoute,
  ]),
  workersRoute.addChildren([
    workersIndexRoute,
    addWorkerRoute,
    editWorkerRoute,
  ]),
  workflowsRoute,
  workflowDetailRoute,
  workflowEditorRoute,
  addWorkflowRoute,
  usersRoute.addChildren([
    usersIndexRoute,
    addUserRoute,
    editUserRoute,
  ]),
  profileRoute,
  aboutRoute,
  updatesRoute,
  settingsRoute,
  connectionsRoute,
  activityRoute,
  developerRoute,
  logsRoute,
  auditLogsRoute,
  schemasRoute,
  secretsRoute,
  modelsRoute,
  aiBudgetRoute,
  lineageRoute,
  healthRoute,
  complianceRoute,
  marketplaceRoute,
  approvalsRoute,
  environmentsRoute,
  promotionsRoute,
  acceptLinkRoute,
  acceptLinkVHostRoute,
  deadLettersRoute,
  loginRoute,
  forgotPasswordRoute,
  setupRoute,
])

/** One router per app; tests build their own so a redirect in one test does not stall the next. */
export const createAppRouter = (queryClient: QueryClient = appQueryClient) => createRouter({
  routeTree,
  context: { queryClient },
  defaultPendingComponent: () => (
    <Center h="100vh">
      <Loader size="xl" />
    </Center>
  ),
  // Run the route's beforeLoad and loader on hover/focus, so by the time the
  // click lands the work is usually already done. Each loader preloads its
  // page's code (lazyPage), and the main pages' loaders also prefetch their
  // main query (lib/pageQueries.ts), so a navigation no longer starts with
  // "fetch the code, render, then fetch the data".
  defaultPreload: 'intent',
  defaultPreloadDelay: 50,
  // Only show the pending screen for a navigation that is actually slow, and
  // never pin it once shown.
  //
  // This was `defaultPendingMs: 0` with `defaultPendingMinMs: 500`: the spinner
  // appeared on any navigation that did not resolve synchronously and was then
  // held for at least half a second, so a warm route that could have painted in
  // 20ms still cost 500ms of full-viewport spinner.
  defaultPendingMs: 300,
  defaultPendingMinMs: 0,
  defaultErrorComponent: ({ error, reset }) => {
    // For 401 Unauthorized, apiFetch already handles redirect
    if (error instanceof Error && error.message === 'Unauthorized') {
      return null;
    }
    if (isChunkLoadError(error)) return <ChunkLoadFailed />;

    return (
      <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
        <Layout>
          <ErrorPage error={error} reset={reset} />
        </Layout>
      </Suspense>
    );
  },
  defaultNotFoundComponent: () => (
    <Suspense fallback={<Center h="100vh"><Loader size="xl" /></Center>}>
      <Layout>
        <NotFoundPage />
      </Layout>
    </Suspense>
  ),
})

export const router = createAppRouter()

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
