import { describe, expect, it } from 'vitest'
import {
  PRIMARY_NAV,
  activityTabs,
  approvalsTabs,
  retiredHubTab,
  collapsesSidebar,
  connectionsTabs,
  developerTabs,
  isCanvasRoute,
  isFlowPage,
  legacyRedirect,
  sectionOf,
  settingsRows,
  subNav,
} from '@/components/layout/nav'

describe('primary navigation', () => {
  it('has exactly six places, in order', () => {
    expect(PRIMARY_NAV.map((n) => n.label)).toEqual(['Home', 'Approvals', 'Flows', 'Connections', 'Activity', 'Settings'])
    expect(PRIMARY_NAV.map((n) => n.to)).toEqual(['/', '/approvals', '/workflows', '/connections', '/activity', '/settings'])
  })

  it('files every page under one of the six places', () => {
    expect(sectionOf('/')).toBe('home')
    expect(sectionOf('/workflows')).toBe('flows')
    expect(sectionOf('/workflows/abc/edit')).toBe('flows')
    expect(sectionOf('/approvals')).toBe('approvals')
    expect(sectionOf('/connections')).toBe('connections')
    // An agent's page sits under Connections, beside its tab.
    expect(sectionOf('/agents/ag1')).toBe('connections')
    expect(sectionOf('/sources/new')).toBe('connections')
    expect(sectionOf('/sinks/k1/edit')).toBe('connections')
    expect(sectionOf('/marketplace')).toBe('connections')
    expect(sectionOf('/activity')).toBe('activity')
    expect(sectionOf('/logs')).toBe('activity')
    expect(sectionOf('/dead-letters')).toBe('activity')
    expect(sectionOf('/audit-logs')).toBe('activity')
    expect(sectionOf('/health')).toBe('activity')
    expect(sectionOf('/lineage')).toBe('activity')
    expect(sectionOf('/compliance')).toBe('activity')
    expect(sectionOf('/ml/models')).toBe('activity')
    expect(sectionOf('/updates')).toBe('settings')
    expect(sectionOf('/ai/budget')).toBe('activity')
    expect(sectionOf('/settings')).toBe('settings')
    expect(sectionOf('/users/new')).toBe('settings')
    expect(sectionOf('/vhosts')).toBe('settings')
    expect(sectionOf('/workers/w1/edit')).toBe('settings')
    expect(sectionOf('/environments')).toBe('settings')
    expect(sectionOf('/promotions')).toBe('settings')
    expect(sectionOf('/profile')).toBe('settings')
    expect(sectionOf('/schemas')).toBe('settings')
    expect(sectionOf('/secrets')).toBe('settings')
    expect(sectionOf('/developer')).toBe('settings')
    expect(sectionOf('/about')).toBe('settings')
    expect(sectionOf('/login')).toBeNull()
  })
})

describe('sidebar on a flow', () => {
  it('collapses to the icon rail whenever a flow is open, in any mode', () => {
    expect(collapsesSidebar('/workflows/new')).toBe(true)
    expect(collapsesSidebar('/workflows/abc')).toBe(true)
    expect(collapsesSidebar('/workflows/abc/edit')).toBe(true)
    expect(collapsesSidebar('/workflows')).toBe(false)
    expect(collapsesSidebar('/')).toBe(false)
  })

  it('goes full-bleed only on the canvas', () => {
    expect(isCanvasRoute('/workflows/new')).toBe(true)
    expect(isCanvasRoute('/workflows/abc/edit')).toBe(true)
    expect(isCanvasRoute('/workflows/abc')).toBe(false)
  })

  it('gives every flow page, read only or editing, the same frame instead of the content card', () => {
    expect(isFlowPage('/workflows/new')).toBe(true)
    expect(isFlowPage('/workflows/abc')).toBe(true)
    expect(isFlowPage('/workflows/abc/edit')).toBe(true)
    expect(isFlowPage('/workflows')).toBe(false)
    expect(isFlowPage('/workflows/abc/runs')).toBe(false)
  })
})

describe('old links keep working', () => {
  it('sends each retired list page to its new home', () => {
    expect(legacyRedirect('/sources')).toEqual({ to: '/connections', search: { tab: 'sources' } })
    expect(legacyRedirect('/sinks')).toEqual({ to: '/connections', search: { tab: 'sinks' } })
    expect(legacyRedirect('/marketplace')).toEqual({ to: '/connections', search: { tab: 'community' } })
    expect(legacyRedirect('/logs')).toEqual({ to: '/activity', search: { tab: 'logs' } })
    expect(legacyRedirect('/dead-letters')).toEqual({ to: '/activity', search: { tab: 'dead-letters' } })
    expect(legacyRedirect('/health')).toEqual({ to: '/activity', search: { tab: 'health' } })
    expect(legacyRedirect('/audit-logs')).toEqual({ to: '/activity', search: { tab: 'audit' } })
    expect(legacyRedirect('/lineage')).toEqual({ to: '/activity', search: { tab: 'lineage' } })
    expect(legacyRedirect('/compliance')).toEqual({ to: '/activity', search: { tab: 'compliance' } })
    expect(legacyRedirect('/ml/models')).toEqual({ to: '/activity', search: { tab: 'ml' } })
    expect(legacyRedirect('/ai/budget')).toEqual({ to: '/activity', search: { tab: 'ai-budget' } })
    expect(legacyRedirect('/schemas')).toEqual({ to: '/developer', search: { tab: 'schemas' } })
    expect(legacyRedirect('/secrets')).toEqual({ to: '/developer', search: { tab: 'secrets' } })
  })

  it('sends the old Activity approvals tab to the Approvals page', () => {
    expect(retiredHubTab('activity', 'approvals')).toEqual({ to: '/approvals', search: { tab: 'held' } })
    expect(retiredHubTab('activity', 'logs')).toBeNull()
    expect(retiredHubTab('connections', 'approvals')).toBeNull()
  })

  it('leaves forms and detail pages where they are', () => {
    expect(legacyRedirect('/sources/new')).toBeNull()
    expect(legacyRedirect('/sinks/k1/edit')).toBeNull()
    expect(legacyRedirect('/workflows/abc')).toBeNull()
    expect(legacyRedirect('/settings')).toBeNull()
  })
})

describe('hub tabs follow the role', () => {
  it('shows every connection tab to everyone', () => {
    expect(connectionsTabs('Viewer').map((t) => t.value)).toEqual(['sources', 'sinks', 'agents', 'ai', 'community'])
  })

  it('keeps the audit log and machine learning behind their roles', () => {
    expect(activityTabs('Viewer').map((t) => t.value)).toEqual(['errors', 'logs', 'dead-letters', 'health', 'lineage', 'compliance', 'ai-budget'])
    expect(activityTabs('Editor').map((t) => t.value)).toContain('ml')
    expect(activityTabs('Editor').map((t) => t.value)).not.toContain('audit')
    expect(activityTabs('Administrator').map((t) => t.value)).toEqual(['errors', 'logs', 'dead-letters', 'health', 'audit', 'lineage', 'compliance', 'ml', 'ai-budget'])
  })

  // Asked Dec 2026: "do we need to go through the workflows one by one to see
  // the errors?" Errors is the first tab so the answer is one click, and it
  // carries how many problems need fixing.
  it('opens Activity on Errors, counting what needs fixing', () => {
    expect(activityTabs('Viewer', 3)[0]).toEqual({ value: 'errors', label: 'Errors', count: 3 })
    expect(activityTabs('Viewer')[0].count).toBe(0)
  })

  it('shows secrets only to those who may change them', () => {
    expect(developerTabs('Viewer').map((t) => t.value)).toEqual(['schemas'])
    expect(developerTabs('Editor').map((t) => t.value)).toEqual(['schemas', 'secrets'])
  })

  it('offers each settings row to the roles that may use it', () => {
    const viewer = settingsRows('Viewer').map((r) => r.label)
    expect(viewer).toEqual(['Environments', 'Developer', 'My account', 'About Hermod'])
    expect(settingsRows('Editor').map((r) => r.label)).toEqual(['Environments', 'Developer', 'My account', 'About Hermod'])
    expect(settingsRows('Administrator').map((r) => r.label)).toEqual([
      'Workspace', 'People', 'Notifications', 'Security', 'Environments', 'Developer', 'Updates', 'Audit log', 'My account', 'About Hermod',
    ])
    // The design's three groups, in its order.
    expect(settingsRows('Administrator').map((r) => r.group)).toEqual([
      'Workspace', 'Workspace', 'Workspace', 'Workspace', 'Platform', 'Platform', 'Platform', 'Platform', 'You', 'You',
    ])
    expect(settingsRows('Administrator').find((r) => r.label === 'Updates')?.to).toBe('/updates')
    expect(settingsRows('Viewer').at(-1)?.to).toBe('/about')
  })
})

describe('approvals', () => {
  it('names the two kinds and shows how many of each wait', () => {
    expect(approvalsTabs({ releases: 2, held: 0, requests: 1, total: 3 })).toEqual([
      { value: 'releases', label: 'Releases', count: 3 },
      { value: 'held', label: 'Held messages', count: 0 },
    ])
  })
})

describe('the open place\'s pages in the sidebar', () => {
  const none = { waiting: { releases: 0, held: 0, requests: 0 }, errors: 0 }

  it('lists Connections\' pages, each a link to its tab', () => {
    expect(subNav('connections', 'Administrator', none).map((l) => [l.label, l.to, l.search.tab])).toEqual([
      ['Sources', '/connections', 'sources'],
      ['Sinks', '/connections', 'sinks'],
      ['Agents', '/connections', 'agents'],
      ['AI connections', '/connections', 'ai'],
      ['Community', '/connections', 'community'],
    ])
  })

  it('lists Activity\'s pages for the role, with the errors that need fixing counted', () => {
    const links = subNav('activity', 'Viewer', { ...none, errors: 2 })
    expect(links.map((l) => l.label)).toEqual(['Errors', 'Logs', 'Dead letters', 'Mesh health', 'Lineage', 'Compliance', 'AI budget'])
    expect(links[0].count).toBe(2)
  })

  it('lists the two kinds of approval with what waits in each', () => {
    const links = subNav('approvals', 'Administrator', { ...none, waiting: { releases: 1, held: 3, requests: 1 } })
    expect(links.map((l) => [l.label, l.count])).toEqual([['Releases', 2], ['Held messages', 3]])
  })

  it('has nothing to list for a place without pages of its own', () => {
    expect(subNav('home', 'Administrator', none)).toEqual([])
    expect(subNav('flows', 'Administrator', none)).toEqual([])
    expect(subNav('settings', 'Administrator', none)).toEqual([])
  })
})
