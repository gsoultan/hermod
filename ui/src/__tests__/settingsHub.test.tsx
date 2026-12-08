import { render, screen, within } from '@testing-library/react'
import { MantineProvider } from '@mantine/core'
import { describe, expect, it, vi } from 'vitest'
import { signInAs } from '../test/setupTests'
import { SettingsHubPage } from '@/pages/hubs/SettingsHubPage'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to, search, ...rest }: any) => <a href={search ? `${to}?${new URLSearchParams(search)}` : to} {...rest}>{children}</a>,
  useNavigate: () => () => {},
}))

describe('settings', () => {
  // The design groups the rows under Workspace, Platform and You, each row
  // with its icon, what it holds, and a chevron.
  it('groups its rows under Workspace, Platform and You', () => {
    signInAs('Administrator', 'root')
    render(<MantineProvider><SettingsHubPage /></MantineProvider>)
    const workspace = screen.getByRole('list', { name: 'Workspace' })
    expect(within(workspace).getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      expect.stringContaining('Workspace'), expect.stringContaining('People'),
      expect.stringContaining('Notifications'), expect.stringContaining('Security'),
    ])
    expect(within(screen.getByRole('list', { name: 'Platform' })).getByRole('link', { name: /Updates/ })).toHaveAttribute('href', '/updates')
    expect(within(screen.getByRole('list', { name: 'You' })).getByRole('link', { name: /About Hermod/ })).toHaveAttribute('href', '/about')
  })

  it('shows a Viewer only the groups it has rows in', () => {
    signInAs('Viewer', 'vee')
    render(<MantineProvider><SettingsHubPage /></MantineProvider>)
    expect(screen.queryByRole('list', { name: 'Workspace' })).not.toBeInTheDocument()
    expect(within(screen.getByRole('list', { name: 'Platform' })).getAllByRole('listitem')).toHaveLength(2)
  })
})
