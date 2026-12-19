import { AppShell, Group, Indicator, NavLink, Text, LoadingOverlay, Box, Select, Tooltip, Stack, ScrollArea, ActionIcon, useMantineColorScheme, Kbd, Menu, Avatar, UnstyledButton, rem } from '@mantine/core';
import { useDisclosure } from '@mantine/hooks';
import React, { useEffect, useRef, useState, type ReactNode } from 'react';
import { Link, useRouterState, useNavigate } from '@tanstack/react-router';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useVHost } from '@/context/VHostContext';
import { apiFetch } from '@/api';
import { connectWithReconnect } from '@/lib/reconnectingSocket';
import { getSessionRole, getSessionUser, clearSession } from '@/auth/session';
import { Spotlight, spotlight } from '@mantine/spotlight';
import '@mantine/spotlight/styles.css';
import { notifications } from '@mantine/notifications';
import { IconActivity, IconBell, IconBolt, IconBraces, IconChevronDown, IconChevronLeft, IconChevronRight, IconCloudUpload, IconDatabase, IconGitBranch, IconGitMerge, IconHistory, IconHome, IconInbox, IconInfoCircle, IconList, IconLogout, IconMoon, IconPlug, IconPlus, IconPuzzle, IconRocket, IconSearch, IconSettings, IconShieldLock, IconSun, IconUser, IconWorld } from '@tabler/icons-react';
import type { Workflow } from '@/types';
import { ErrorBoundary } from './ErrorBoundary';
import { useConfirm } from '@/components/common/ConfirmProvider';
import { EnvironmentLine } from './EnvironmentBadge';
import { ThemeToggle } from './ThemeToggle';
import { useWaitingApprovals } from '@/lib/approvals';
import { useErrorsNeedingYou } from '@/lib/workflowErrors';
import { BOTTOM_TABS_HEIGHT, FLOW_ACTIONS_HEIGHT, PRIMARY_NAV, activeSubNav, collapsesSidebar, subNav, isCanvasRoute as canvasRoute, isFlowPage as flowPage, sectionOf, type Section } from './nav';
import { errorMessage, errorStatus } from '@/lib/errorFields';

interface LayoutProps {
  children: ReactNode;
}

/** A Tabler icon, as the nav draws it. */
type NavIcon = React.ComponentType<{ size?: string | number; stroke?: number }>;

const NAV_ICONS: Record<Section, NavIcon> = {
  home: IconHome,
  approvals: IconInbox,
  flows: IconGitBranch,
  connections: IconPlug,
  activity: IconActivity,
  settings: IconSettings,
};

interface SideLinkProps {
  to: string;
  label: string;
  icon: NavIcon;
  badge?: React.ReactNode;
  /** Shown as a dot on the icon when the rail is folded and the badge has no room. */
  dot?: boolean;
  active: boolean;
  desktopOpened: boolean;
}

const SideLink = ({ to, label, icon: Icon, badge, dot, active, desktopOpened }: SideLinkProps) => {
  const link = (
    <NavLink
      component={Link}
      to={to}
      label={desktopOpened ? label : null}
      leftSection={!desktopOpened && dot
        ? <Indicator color="red" size={8} offset={2}><Icon size="1.2rem" stroke={1.6} /></Indicator>
        : <Icon size="1.2rem" stroke={1.6} />}
      rightSection={desktopOpened ? badge : null}
      active={active}
      aria-current={active ? 'page' : undefined}
      variant="light"
      styles={{
        root: {
          justifyContent: desktopOpened ? 'flex-start' : 'center',
          paddingLeft: desktopOpened ? 'var(--mantine-spacing-sm)' : 0,
          paddingRight: desktopOpened ? 'var(--mantine-spacing-sm)' : 0,
          borderRadius: 'var(--mantine-radius-md)',
          height: rem(40),
          marginBottom: '2px',
          transition: 'all 0.2s ease',
          // Collapsed, the row fills the rail and centres the icon, so the
          // active highlight reads as a symmetric tile.
          ...(desktopOpened ? null : { width: '100%', height: rem(44), gap: 0 }),
        },
        // With no label to hold, the body still claims the row's free space and
        // pushes the icon left of centre. Remove it when collapsed.
        body: desktopOpened ? undefined : { display: 'none' },
        section: {
          marginRight: desktopOpened ? 'var(--mantine-spacing-xs)' : 0,
          ...(desktopOpened ? null : { marginInline: 0 }),
        },
        label: {
          fontWeight: 500,
          fontSize: 'var(--mantine-font-size-sm)',
        }
      }}
    />
  );

  if (desktopOpened) {
    return link;
  }

  return (
    <Tooltip label={label} position="right" withArrow transitionProps={{ duration: 0 }}>
      {link}
    </Tooltip>
  );
};

export function Layout({ children }: LayoutProps) {
  const confirm = useConfirm();
  const queryClient = useQueryClient();
  const [desktopOpened, { toggle: toggleDesktop, open: openDesktop, close: closeDesktop }] =
    useDisclosure(true);
  const routerState = useRouterState();
  const navigate = useNavigate();
  const activePage = routerState.location.pathname;
  const section = sectionOf(activePage);
  // The editor is an infinite canvas rather than a document. It gets a
  // full-bleed shell: the surrounding card, padding and border are dropped so
  // the canvas gets the viewport instead of ~34px of chrome per axis.
  const isCanvasRoute = canvasRoute(activePage);
  // A flow's pages bring their own gutter and canvas card; see FlowHeader.
  const isFlowPage = flowPage(activePage);
  // Whenever a flow is open, read only or in the editor, the sidebar folds to
  // its icon rail so the diagram gets the width.
  const foldsSidebar = collapsesSidebar(activePage);

  // The pre-flow state is remembered and restored on the way out, and the
  // toggle still works while inside, so this is a smarter default rather than
  // something the user has to fight.
  const navbarStateBeforeCanvas = useRef<boolean | null>(null);
  useEffect(() => {
    if (foldsSidebar) {
      if (navbarStateBeforeCanvas.current === null) {
        navbarStateBeforeCanvas.current = desktopOpened;
        if (desktopOpened) closeDesktop();
      }
      return;
    }
    if (navbarStateBeforeCanvas.current !== null) {
      if (navbarStateBeforeCanvas.current) openDesktop();
      navbarStateBeforeCanvas.current = null;
    }
    // desktopOpened is intentionally omitted: this must react to route changes
    // only, or the user's own toggle inside the editor would be undone.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [foldsSidebar, closeDesktop, openDesktop]);
  // The first render on a flow route must already be folded: the effect above
  // runs after paint, and a frame of the wide sidebar on top of the canvas is
  // a visible jump.
  const navOpen = desktopOpened && !(foldsSidebar && navbarStateBeforeCanvas.current === null);
  const role = getSessionRole();
  const isAdmin = role === 'Administrator';
  const canEdit = role === 'Administrator' || role === 'Editor';
  const { colorScheme, toggleColorScheme } = useMantineColorScheme();
  const dark = colorScheme === 'dark';

  const { data: dashboardStats } = useQuery({
    queryKey: ['dashboard-stats'],
    queryFn: async () => {
      const res = await apiFetch('/api/dashboard/stats');
      return res.json();
    },
    enabled: activePage !== '/login' && activePage !== '/setup' && activePage !== '/forgot-password',
  });

  const { data: workflowsResponse } = useQuery({
    queryKey: ['workflows-spotlight'],
    queryFn: async () => {
      const res = await apiFetch('/api/workflows');
      return res.json();
    },
    enabled: activePage !== '/login' && activePage !== '/setup' && activePage !== '/forgot-password',
  });

  const { data: versionData } = useQuery({
    queryKey: ['version'],
    queryFn: async () => {
      const res = await apiFetch('/api/version');
      return res.json();
    },
    staleTime: Infinity,
    enabled: activePage !== '/login' && activePage !== '/setup' && activePage !== '/forgot-password',
  });

  const isLoading = routerState.isLoading;
  const workflows = workflowsResponse?.data || [];

  // "v1.2.5-0.20260730072614-816c03f6a612+dirty (Enterprise Edition)" → "v1.2.5".
  // Match the semver head rather than stripping the tail: Go's pseudo-version
  // suffix starts "-0.<timestamp>", so a "hyphen followed by digits" rule misses it.
  const releaseTag = (versionData?.version || '').match(/^v?\d+\.\d+\.\d+/)?.[0] || '';

  // Whether the numbers on screen are current: the top bar's Live pill.
  const [live, setLive] = useState<'connecting' | 'live' | 'offline'>('connecting');

  useEffect(() => {
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = `${protocol}//${window.location.host}/api/ws/dashboard`;
    // Re-opened after a drop; opened once, as it was, the header counts
    // stopped moving after a server restart until the page was reloaded.
    return connectWithReconnect(() => wsUrl, (event) => {
      try {
        const data = JSON.parse(event.data);
        queryClient.setQueryData(['dashboard-stats'], data);
        setLive('live');
      } catch (err) {
        console.error('Failed to parse dashboard stats in layout', err);
      }
    }, (open) => setLive(open ? 'live' : 'offline'));
  }, [queryClient]);

  const { selectedVHost, setSelectedVHost, availableVHosts, setAvailableVHosts } = useVHost();

  // The vhost list behind the header picker, read through React Query.
  //
  // This was a bare async function inside an effect: no cancellation, so a
  // route change mid-request threw "Failed to fetch" into the console and then
  // set context state from a page the user had already left; and no cache, so
  // every navigation refetched it. The query is cancelled with the route,
  // cached for a minute, and deduped across renders.
  const isPublicRoute = activePage === '/login' || activePage === '/setup' || activePage === '/forgot-password';
  //
  // Keyed under the ['vhosts'] family on purpose: VHostForm and VHostsPage
  // invalidate ['vhosts'] after a create or delete, and invalidation matches by
  // prefix, so this list refreshes with them. A key of its own would have left
  // the header picker a minute behind a vhost the user had just created.
  const { data: vhostNames } = useQuery({
    queryKey: ['vhosts', 'names'],
    enabled: !isPublicRoute,
    staleTime: 60_000,
    queryFn: async ({ signal }) => {
      // apiFetch throws on any non-OK response, so a refusal arrives here as
      // an exception — testing res.ok after it, as this used to, meant the
      // fallback below could never run. 401 is left to apiFetch's redirect.
      try {
        const res = await apiFetch('/api/vhosts', { signal, silent: true });
        const body = await res.json();
        const list = body && Array.isArray(body.data) ? body.data : [];
        return list.map((v: { name?: unknown }) => String(v.name)).sort();
      } catch (err) {
        if (signal.aborted || errorStatus(err) === undefined || errorStatus(err) === 401) throw err;
      }
      // Not permitted to list vhosts: derive them from what this user can see.
      // Either list may be refused too; one that is contributes nothing.
      const dataOf = async (url: string) => {
        try {
          const res = await apiFetch(url, { signal, silent: true });
          return (await res.json())?.data || [];
        } catch (err) {
          if (signal.aborted || errorStatus(err) === 401) throw err;
          return [];
        }
      };
      const [sources, sinks] = await Promise.all([dataOf('/api/sources'), dataOf('/api/sinks')]);
      const names = new Set<string>();
      for (const s of sources) if (s.vhost) names.add(s.vhost);
      for (const s of sinks) if (s.vhost) names.add(s.vhost);
      return Array.from(names).sort();
    },
  });

  useEffect(() => {
    if (vhostNames) setAvailableVHosts(vhostNames);
  }, [vhostNames, setAvailableVHosts]);

  // What waits for your decision, for the Approvals badge; nothing is asked while signed out.
  const waitingByKind = useWaitingApprovals();
  const waiting = waitingByKind.total;
  // Problems still failing or flows stopped, across every flow (Activity › Errors).
  const errorsNeedingYou = useErrorsNeedingYou(selectedVHost);

  if (isPublicRoute) {
    return <main>{children}</main>;
  }

  const handleLogout = async () => {
    // Ask the server to expire the session cookie. Clearing client state alone
    // is not a logout: the cookie is the credential, and it would otherwise stay
    // valid for its full 24 hours with the browser still holding it.
    try {
      await apiFetch('/api/logout', { method: 'POST', silent: true });
    } catch {
      // Even if the call fails, drop local state and leave — staying on an
      // authenticated-looking page after the user asked to leave is worse.
    }
    clearSession();
    navigate({
      to: '/login',
      search: {
        redirect: activePage,
      },
    });
  };

  const safeVhosts = Array.isArray(availableVHosts) ? availableVHosts : [];
  const vhostOptions = [
    { value: 'all', label: 'All virtual hosts' },
    ...safeVhosts.map((v: string) => ({ value: v, label: v }))
  ];

  const spotlightActions = [
    {
      id: 'home',
      label: 'Home',
      description: 'What needs you, and your flows',
      onClick: () => navigate({ to: '/' }),
      leftSection: <IconHome size="1.2rem" />,
    },
    {
      id: 'approvals',
      label: 'Approvals',
      description: 'Releases and held messages waiting for a decision',
      onClick: () => navigate({ to: '/approvals' }),
      leftSection: <IconInbox size="1.2rem" />,
    },
    {
      id: 'flows',
      label: 'Flows',
      description: 'Every flow, with its switch',
      onClick: () => navigate({ to: '/workflows' }),
      leftSection: <IconGitBranch size="1.2rem" />,
    },
    ...workflows.slice(0, 10).map((wf: Workflow) => ({
      id: `wf-${wf.id}`,
      label: `Flow: ${wf.name}`,
      description: `Virtual host ${wf.vhost} · ${wf.active ? 'On' : 'Off'}`,
      onClick: () => navigate({ to: `/workflows/$id`, params: { id: wf.id } }),
      leftSection: <IconGitBranch size="1.2rem" color={wf.active ? 'var(--mantine-color-green-6)' : 'var(--mantine-color-gray-6)'} />,
    })),
    {
      id: 'create-workflow',
      label: 'New flow',
      description: 'Start a flow from a blank canvas',
      onClick: () => navigate({ to: '/workflows/new' }),
      leftSection: <IconPlus size="1.2rem" />,
    },
    // Action-oriented commands
    ...(canEdit ? [{
      id: 'start-all-vhost',
      label: 'Start every flow in this virtual host',
      description: selectedVHost && selectedVHost !== 'all' ? `Virtual host ${selectedVHost}` : 'Pick a virtual host first',
      onClick: async () => {
        if (!selectedVHost || selectedVHost === 'all') {
          notifications.show({ title: 'Pick a virtual host', message: 'Pick one virtual host to start all of its flows.', color: 'orange' });
          return;
        }
        if (!await confirm({ title: 'Start all flows', message: `Start every flow in virtual host "${selectedVHost}"?`, confirmLabel: 'Start all' })) return;
        try {
          const res = await apiFetch(`/api/workflows?vhost=${encodeURIComponent(selectedVHost)}`, { silent: true });
          const data = await res.json();
          const ids = (data.data || []).map((w: { id: string }) => w.id);
          if (ids.length === 0) {
            notifications.show({ id: 'start-all-no-workflows', title: 'No flows', message: `Virtual host ${selectedVHost} has no flows.`, color: 'gray' });
            return;
          }
          await apiFetch('/api/workflows/batch/toggle', { method: 'POST', body: JSON.stringify({ ids, active: true }), silent: true });
          notifications.show({ id: 'start-all-success', title: 'Started', message: `Asked ${ids.length} flows in ${selectedVHost} to start.`, color: 'green' });
        } catch (e) {
          notifications.show({ id: 'start-all-error', title: 'Error', message: errorMessage(e) || 'The flows did not start', color: 'red' });
        }
      },
      leftSection: <IconRocket size="1.2rem" />,
    }] : []),
    ...(canEdit ? [{
      id: 'stop-all-vhost',
      label: 'Stop every flow in this virtual host',
      description: selectedVHost && selectedVHost !== 'all' ? `Virtual host ${selectedVHost}` : 'Pick a virtual host first',
      onClick: async () => {
        if (!selectedVHost || selectedVHost === 'all') {
          notifications.show({ title: 'Pick a virtual host', message: 'Pick one virtual host to stop all of its flows.', color: 'orange' });
          return;
        }
        if (!await confirm({ title: 'Stop all flows', message: `Stop every flow in virtual host "${selectedVHost}"?`, consequence: 'In-flight messages are drained, but ingestion stops immediately.', confirmLabel: 'Stop all', danger: true })) return;
        try {
          const res = await apiFetch(`/api/workflows?vhost=${encodeURIComponent(selectedVHost)}`, { silent: true });
          const data = await res.json();
          const ids = (data.data || []).map((w: { id: string }) => w.id);
          if (ids.length === 0) {
            notifications.show({ id: 'stop-all-no-workflows', title: 'No flows', message: `Virtual host ${selectedVHost} has no flows.`, color: 'gray' });
            return;
          }
          await apiFetch('/api/workflows/batch/toggle', { method: 'POST', body: JSON.stringify({ ids, active: false }), silent: true });
          notifications.show({ id: 'stop-all-success', title: 'Stopped', message: `Asked ${ids.length} flows in ${selectedVHost} to stop.`, color: 'green' });
        } catch (e) {
          notifications.show({ id: 'stop-all-error', title: 'Error', message: errorMessage(e) || 'The flows did not stop', color: 'red' });
        }
      },
      leftSection: <IconActivity size="1.2rem" />,
    }] : []),
    // Per-workflow quick actions (top 5)
    ...(canEdit ? workflows.slice(0, 5).flatMap((wf: Workflow) => ([
      {
        id: `start-${wf.id}`,
        label: `Start: ${wf.name}`,
        description: `Virtual host ${wf.vhost}`,
        onClick: async () => {
          try {
            await apiFetch(`/api/workflows/${wf.id}/toggle`, { method: 'POST', silent: true });
            notifications.show({ id: `wf-start-${wf.id}`, title: 'Flow', message: `Asked "${wf.name}" to start`, color: 'green' });
          } catch (e) {
            notifications.show({ id: `wf-start-error-${wf.id}`, title: 'Error', message: errorMessage(e) || 'The flow did not start', color: 'red' });
          }
        },
        leftSection: <IconRocket size="1.2rem" />,
      },
      {
        id: `stop-${wf.id}`,
        label: `Stop: ${wf.name}`,
        description: `Virtual host ${wf.vhost}`,
        onClick: async () => {
          if (!await confirm({ title: 'Stop flow', message: `Stop "${wf.name}"?`, confirmLabel: 'Stop', danger: true })) return;
          try {
            await apiFetch(`/api/workflows/${wf.id}/toggle`, { method: 'POST', silent: true });
            notifications.show({ id: `wf-stop-${wf.id}`, title: 'Flow', message: `Asked "${wf.name}" to stop`, color: 'green' });
          } catch (e) {
            notifications.show({ id: `wf-stop-error-${wf.id}`, title: 'Error', message: errorMessage(e) || 'The flow did not stop', color: 'red' });
          }
        },
        leftSection: <IconActivity size="1.2rem" />,
      },
      {
        id: `drain-${wf.id}`,
        label: `Replay dead letters: ${wf.name}`,
        description: `Replay the failed messages waiting on the Dead Letters page`,
        onClick: async () => {
          if (!await confirm({ title: 'Replay dead letters', message: `Replay the dead letters waiting for "${wf.name}"?`, consequence: 'Each one is sent again from the node or sink that failed it. Those that go through leave the Dead Letters page; those that fail again stay.', confirmLabel: 'Replay' })) return;
          try {
            await apiFetch(`/api/workflows/${wf.id}/drain`, { method: 'POST', silent: true });
            notifications.show({ id: `wf-drain-${wf.id}`, title: 'Dead letters', message: `Replaying the dead letters waiting for "${wf.name}"`, color: 'blue' });
          } catch (e) {
            notifications.show({ id: `wf-drain-error-${wf.id}`, title: 'Error', message: errorMessage(e) || 'Could not replay the dead letters', color: 'red' });
          }
        },
        leftSection: <IconHistory size="1.2rem" />,
      }
    ])) : []),
    {
      id: 'connections',
      label: 'Connections',
      description: 'Sources, sinks and community connectors',
      onClick: () => navigate({ to: '/connections' }),
      leftSection: <IconPlug size="1.2rem" />,
    },
    {
      id: 'activity',
      label: 'Activity',
      description: 'Logs, dead letters, mesh health and insights',
      onClick: () => navigate({ to: '/activity' }),
      leftSection: <IconActivity size="1.2rem" />,
    },
    {
      id: 'sources',
      label: 'Sources',
      description: 'Manage data sources',
      onClick: () => navigate({ to: '/connections', search: { tab: 'sources' } }),
      leftSection: <IconDatabase size="1.2rem" />,
    },
    {
      id: 'sinks',
      label: 'Sinks',
      description: 'Manage data destinations',
      onClick: () => navigate({ to: '/connections', search: { tab: 'sinks' } }),
      leftSection: <IconCloudUpload size="1.2rem" />,
    },
    {
      id: 'logs',
      label: 'Logs',
      description: 'View system logs',
      onClick: () => navigate({ to: '/activity', search: { tab: 'logs' } }),
      leftSection: <IconList size="1.2rem" />,
    },
    {
      id: 'schemas',
      label: 'Schemas',
      description: 'Manage data contracts',
      onClick: () => navigate({ to: '/schemas' }),
      leftSection: <IconBraces size="1.2rem" />,
    },
    {
      id: 'lineage',
      label: 'Data Lineage',
      description: 'Data flow per vhost, and what breaks if a source changes',
      onClick: () => navigate({ to: '/activity', search: { tab: 'lineage' } }),
      leftSection: <IconGitMerge size="1.2rem" />,
    },
    {
      id: 'compliance',
      label: 'Compliance',
      description: 'Security and governance reports',
      onClick: () => navigate({ to: '/activity', search: { tab: 'compliance' } }),
      leftSection: <IconShieldLock size="1.2rem" />,
    },
    {
      id: 'marketplace',
      label: 'Marketplace',
      description: 'Install community plugins',
      onClick: () => navigate({ to: '/connections', search: { tab: 'community' } }),
      leftSection: <IconPuzzle size="1.2rem" />,
    },
    {
      id: 'health',
      label: 'Mesh Health',
      description: 'Global cluster status',
      onClick: () => navigate({ to: '/activity', search: { tab: 'health' } }),
      leftSection: <IconActivity size="1.2rem" />,
    },
    {
      id: 'settings',
      label: 'Settings',
        description: 'System configuration',
        onClick: () => navigate({ to: '/settings' }),
        leftSection: <IconSettings size="1.2rem" />,
    },
    {
      id: 'toggle-theme',
      label: 'Toggle theme',
      description: `Switch to ${dark ? 'light' : 'dark'} mode`,
      onClick: () => toggleColorScheme(),
      leftSection: dark ? <IconSun size="1.2rem" /> : <IconMoon size="1.2rem" />,
    }
  ];

  const user = getSessionUser();
  const initial = user?.username?.charAt(0).toUpperCase() || '?';
  const vhostLabel = selectedVHost && selectedVHost !== 'all' ? selectedVHost : 'All virtual hosts';
  const problems = Number(dashboardStats?.failed_workflows) || 0;
  // Counts beside a place, as the design draws them: a quiet pill for what
  // waits for a decision, a red one for what is failing.
  const navBadge = (key: Section) => {
    if (key === 'flows' && problems > 0) {
      return <span className="hermod-nav-count" data-tone="err" aria-label={`${problems} flows with problems`}>{problems}</span>;
    }
    if (key === 'activity' && errorsNeedingYou > 0) {
      return <span className="hermod-nav-count" data-tone="err" aria-label={`${errorsNeedingYou} errors need fixing`}>{errorsNeedingYou}</span>;
    }
    if (key === 'approvals' && waiting > 0) {
      return <span className="hermod-nav-count" aria-label={`${waiting} waiting for you`}>{waiting}</span>;
    }
    return null;
  };

  // The open place's own pages, listed under it so that a page such as Dead
  // letters is found from the menu rather than behind a second row of tabs.
  const subLinks = subNav(section, role, { waiting: waitingByKind, errors: errorsNeedingYou });
  const activeSub = activeSubNav(activePage, (routerState.location as { search?: { tab?: unknown } }).search?.tab, subLinks);
  const sectionLabel = PRIMARY_NAV.find((item) => item.key === section)?.label;
  const subLabel = subLinks.find((l) => l.value === activeSub)?.label;

  const subList = (item: (typeof PRIMARY_NAV)[number]) => (
    <ul className="hermod-subnav" aria-label={`${item.label} pages`}>
      {subLinks.map((l) => (
        <li key={l.value}>
          <Link
            to={l.to}
            search={l.search}
            className="hermod-subnav-link"
            aria-current={l.value === activeSub ? 'page' : undefined}
          >
            <span>{l.label}</span>
            {l.count ? <span className="hermod-subnav-count">{l.count}</span> : null}
          </Link>
        </li>
      ))}
    </ul>
  );

  const settingsItem = PRIMARY_NAV.find((item) => item.key === 'settings')!;
  const navLinks = (compact: boolean) => PRIMARY_NAV.filter((item) => item.key !== 'settings').map((item) => (
    <React.Fragment key={item.key}>
      <SideLink
        to={item.to}
        label={item.label}
        icon={NAV_ICONS[item.key]}
        active={section === item.key}
        desktopOpened={compact}
        badge={navBadge(item.key)}
        dot={navBadge(item.key) !== null}
      />
      {compact && section === item.key && subLinks.length > 0 && subList(item)}
    </React.Fragment>
  ));

  const topHeader = (
    <AppShell.Header className="hermod-topbar">
      <Group h="100%" px="md" justify="space-between" wrap="nowrap">
        <Box component="nav" aria-label="Breadcrumb" className="hermod-crumbs">
          <span className={subLabel ? undefined : 'hermod-crumb-current'}>{sectionLabel ?? 'Hermod'}</span>
          {subLabel && (
            <>
              <IconChevronRight size="0.8rem" aria-hidden className="hermod-crumb-sep" />
              {/* The place's other pages are one click away here too, for when
                  the sidebar is folded to its icon rail and cannot list them. */}
              <Menu position="bottom-start" shadow="md" withinPortal>
                <Menu.Target>
                  <UnstyledButton className="hermod-crumb-current" aria-label={`${subLabel}, other ${sectionLabel} pages`}>
                    {subLabel} <IconChevronDown size="0.75rem" aria-hidden style={{ verticalAlign: 'middle' }} />
                  </UnstyledButton>
                </Menu.Target>
                <Menu.Dropdown>
                  {subLinks.map((l) => (
                    <Menu.Item key={l.value} onClick={() => navigate({ to: l.to, search: l.search })} fw={l.value === activeSub ? 600 : undefined}>
                      {l.label}
                    </Menu.Item>
                  ))}
                </Menu.Dropdown>
              </Menu>
            </>
          )}
        </Box>
        <Group gap={8} wrap="nowrap">
          <span role="status" className="hermod-live" data-state={live}>
            <i aria-hidden />
            {live === 'live' ? 'Live' : live === 'offline' ? 'Reconnecting' : 'Connecting'}
          </span>
          <ThemeToggle bordered />
          <Tooltip label={errorsNeedingYou > 0 ? `${errorsNeedingYou} errors need fixing` : 'Nothing needs fixing'} withArrow transitionProps={{ duration: 0 }}>
            <ActionIcon
              component={Link}
              to="/activity"
              search={{ tab: 'errors' } as any}
              variant="default"
              size="lg"
              className="hermod-topbar-button"
              aria-label={errorsNeedingYou > 0 ? `${errorsNeedingYou} errors need fixing` : 'Nothing needs fixing'}
            >
              <Indicator color="red" size={7} offset={1} disabled={errorsNeedingYou === 0}>
                <IconBell size="1.05rem" stroke={1.6} />
              </Indicator>
            </ActionIcon>
          </Tooltip>
        </Group>
      </Group>
    </AppShell.Header>
  );

  const accountMenu = (
    <Menu
      shadow="md"
      width={260}
      position={navOpen ? 'top-start' : 'right-end'}
      withArrow
      trapFocus={false}
      transitionProps={{ transition: 'pop' }}
    >
      <Menu.Target>
        <UnstyledButton
          aria-label="Account menu"
          title="Account"
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: rem(10),
            width: '100%',
            padding: navOpen ? `${rem(6)} ${rem(8)}` : rem(6),
            justifyContent: navOpen ? 'flex-start' : 'center',
            borderRadius: 'var(--mantine-radius-md)',
          }}
        >
          <Avatar size="sm" radius="xl" color="indigo">{initial}</Avatar>
          {navOpen && (
            <Box style={{ minWidth: 0 }}>
              <Text size="sm" fw={500} truncate="end">{user?.username}</Text>
              <Text size="xs" c="dimmed" truncate="end">{vhostLabel}</Text>
            </Box>
          )}
        </UnstyledButton>
      </Menu.Target>

      <Menu.Dropdown>
        <Menu.Label>{user?.username} · {role}</Menu.Label>
        <Box px="sm" pb="xs">
          <Select
            label="Virtual host"
            size="xs"
            data={vhostOptions}
            value={selectedVHost}
            onChange={(value) => setSelectedVHost(value || 'all')}
            leftSection={<IconWorld size="1rem" stroke={1.5} />}
            comboboxProps={{ withinPortal: false }}
            allowDeselect={false}
          />
        </Box>
        <Menu.Divider />
        <Menu.Item leftSection={<IconUser size="1rem" stroke={1.5} />} onClick={() => navigate({ to: '/profile' })}>
          My account
        </Menu.Item>
        {isAdmin && (
          <Menu.Item leftSection={<IconSettings size="1rem" stroke={1.5} />} onClick={() => navigate({ to: '/settings' })}>
            Settings
          </Menu.Item>
        )}
        <Menu.Item leftSection={<IconInfoCircle size="1rem" stroke={1.5} />} onClick={() => navigate({ to: '/about' })}>
          About Hermod
        </Menu.Item>
        <Menu.Divider />
        <Menu.Item color="red" leftSection={<IconLogout size="1rem" stroke={1.5} />} onClick={handleLogout}>
          Sign out
        </Menu.Item>
        <Menu.Label>
          <Tooltip label={versionData?.version ? `Hermod ${versionData.version}` : 'Hermod'} multiline w={280} withArrow>
            <span>Hermod {releaseTag}</span>
          </Tooltip>
        </Menu.Label>
      </Menu.Dropdown>
    </Menu>
  );

  return (
    <>
    <Spotlight
      actions={spotlightActions}
      shortcut={['mod + K', '/']}
      nothingFound="Nothing found..."
      highlightQuery
      searchProps={{
        leftSection: <IconSearch size="1.2rem" stroke={1.5} />,
        placeholder: 'Search for pages, flows, connections...',
      }}
      limit={7}
    />
    <AppShell
      layout="alt"
      header={isFlowPage ? undefined : { height: 52 }}
      navbar={{
        width: navOpen ? 232 : 64,
        breakpoint: 'sm',
        // Phones get the bottom tabs instead of a drawer.
        collapsed: { mobile: true },
      }}
      padding={0}
    >
      {!isFlowPage && topHeader}
      <AppShell.Navbar p={navOpen ? 'sm' : 'xs'} withBorder className="hermod-sidebar">
        <AppShell.Section>
          <Group justify={navOpen ? 'space-between' : 'center'} gap="xs" wrap="nowrap" pb="sm" pt={4} px={navOpen ? 4 : 0}>
            <Group gap={10} wrap="nowrap" style={{ minWidth: 0 }}>
              <Box
                aria-hidden
                style={{
                  width: rem(28), height: rem(28), borderRadius: rem(8), display: 'grid', placeItems: 'center',
                  background: 'var(--mantine-primary-color-filled)', color: 'white', flex: 'none',
                }}
              >
                <IconBolt size="1rem" stroke={2} />
              </Box>
              {navOpen && (
                <Box style={{ minWidth: 0 }}>
                  <Text fw={600} size="sm" lh={1.25} truncate="end">Hermod</Text>
                  <EnvironmentLine fallback={releaseTag || undefined} />
                </Box>
              )}
            </Group>
            {navOpen && (
              <ActionIcon
                variant="subtle"
                color="gray"
                onClick={toggleDesktop}
                aria-label="Collapse sidebar"
                title="Collapse sidebar"
                visibleFrom="sm"
              >
                <IconChevronLeft size="1rem" />
              </ActionIcon>
            )}
          </Group>
          {!navOpen && (
            <Tooltip label="Expand sidebar" position="right" withArrow transitionProps={{ duration: 0 }}>
              <ActionIcon
                variant="default"
                onClick={toggleDesktop}
                aria-label="Expand sidebar"
                mb="xs"
                style={{ width: '100%', height: rem(28) }}
              >
                <IconChevronRight size="0.9rem" />
              </ActionIcon>
            </Tooltip>
          )}
          {navOpen ? (
            <UnstyledButton onClick={spotlight.open} className="hermod-sidebar-search" aria-label="Search (⌘K)">
              <IconSearch size="0.95rem" stroke={1.6} aria-hidden />
              <span>Search</span>
              <Kbd size="xs" ml="auto">⌘K</Kbd>
            </UnstyledButton>
          ) : (
            <Tooltip label="Search (⌘K)" position="right" withArrow transitionProps={{ duration: 0 }}>
              <ActionIcon variant="subtle" color="gray" onClick={spotlight.open} aria-label="Search" mb={6} style={{ width: '100%', height: rem(40) }}>
                <IconSearch size="1.2rem" stroke={1.6} />
              </ActionIcon>
            </Tooltip>
          )}
        </AppShell.Section>

        <AppShell.Section grow component={ScrollArea} mx={navOpen ? '-sm' : '-xs'} px={navOpen ? 'sm' : 'xs'}>
          <Stack component="nav" aria-label="Main" gap={0}>
            {navLinks(navOpen)}
          </Stack>
        </AppShell.Section>

        <AppShell.Section pt="xs">
          <Stack component="nav" aria-label="Settings and account" gap={2}>
            <SideLink
              to={settingsItem.to}
              label={settingsItem.label}
              icon={NAV_ICONS.settings}
              active={section === 'settings'}
              desktopOpened={navOpen}
            />
            {accountMenu}
          </Stack>
        </AppShell.Section>
      </AppShell.Navbar>

      <AppShell.Main bg="var(--mantine-color-body)">
        <Box
          p={isFlowPage ? 0 : { base: 'md', sm: 'xl' }}
          h="100%"
          style={isFlowPage ? {
            // A flow page sits straight on the page background with its own
            // gutter, header and canvas card, the same in the view and the
            // editor. The editor sizes itself from the viewport (see
            // WorkflowEditorPage), so this wrapper must not impose or clip a
            // height of its own.
            minHeight: 0,
            overflow: isCanvasRoute ? 'hidden' : undefined,
          } : {
            // Pages sit straight on the page, without a card around them: the
            // header and sidebar are separated by one soft line each.
            minHeight: 'calc(100vh - 52px)',
          }}
        >
          <LoadingOverlay
            visible={isLoading}
            zIndex={1000}
            overlayProps={{
              radius: "md",
              blur: 2,
              // Do not block user interactions (typing/clicks) if overlay remains visible longer than expected
              style: { pointerEvents: 'none' }
            }}
          />
          <ErrorBoundary resetKey={activePage}>
            {/* Every page but a flow's shares one frame: 1120px, centred, so
                their titles and tables start at the same edge. Pages used to
                set their own width, or none, and no two lined up. */}
            {isFlowPage ? children : <Box className="hermod-page">{children}</Box>}
          </ErrorBoundary>
        </Box>
        {/* Room for the bottom tabs, or a flow page's action bar, on a phone; nothing on wider screens. */}
        <Box hiddenFrom="sm" h={isFlowPage ? FLOW_ACTIONS_HEIGHT : BOTTOM_TABS_HEIGHT} />
      </AppShell.Main>

      {/* A flow page puts its own actions along the bottom instead. */}
      {!isFlowPage && (
        <Box
          component="nav"
          aria-label="Bottom tabs"
          hiddenFrom="sm"
          style={{
            position: 'fixed', left: 0, right: 0, bottom: 0, zIndex: 200,
            height: BOTTOM_TABS_HEIGHT, boxSizing: 'border-box',
            display: 'grid', gridTemplateColumns: `repeat(${PRIMARY_NAV.length}, 1fr)`,
            borderTop: '1px solid var(--app-shell-border-color)',
            background: 'var(--mantine-color-body)',
            paddingBottom: 'env(safe-area-inset-bottom)',
          }}
        >
          {PRIMARY_NAV.map((item) => {
            const Icon = NAV_ICONS[item.key];
            const active = section === item.key;
            return (
              <UnstyledButton
                key={item.key}
                component={Link}
                to={item.to}
                aria-current={active ? 'page' : undefined}
                aria-label={item.key === 'approvals' && waiting > 0 ? `Approvals, ${waiting} waiting` : undefined}
                style={{
                  display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', gap: 2,
                  minHeight: rem(56), fontSize: rem(11), fontWeight: 500,
                  color: active ? 'var(--mantine-color-indigo-6)' : 'var(--mantine-color-dimmed)',
                }}
              >
                {item.key === 'approvals' && waiting > 0 ? (
                  <Indicator color="red" size={16} offset={2} label={waiting > 99 ? '99+' : waiting} aria-hidden style={{ display: 'flex' }}>
                    <Icon size="1.4rem" stroke={1.6} />
                  </Indicator>
                ) : <Icon size="1.4rem" stroke={1.6} />}
                {item.label}
              </UnstyledButton>
            );
          })}
        </Box>
      )}
    </AppShell>
    </>
  );
}
