import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { describe, expect, it } from 'vitest'
import { AgentToken, installCommands, windowsInstallCommands } from '@/pages/agents/AgentToken'

/**
 * A new token is shown with the commands that install the agent as a service.
 * hermod-agent runs as a Windows service too (docs/hermod-agent.md), so the
 * dialog gives the PowerShell steps as well as the Linux and macOS ones.
 */
const token = 'hag_ag1_abc-DEF_123'

describe('install commands', () => {
  it('puts the token in a file only root reads on Linux and macOS', () => {
    const c = installCommands(token, 'hermod.example.com')
    expect(c).toContain(`'${token}' | sudo tee /etc/hermod-agent/token`)
    expect(c).toContain('sudo hermod-agent -service install -server hermod.example.com:PORT -token-file /etc/hermod-agent/token')
  })

  it('gives the PowerShell steps for Windows, with the token in a file only SYSTEM and Administrators read', () => {
    expect(windowsInstallCommands(token, 'hermod.example.com').split('\n')).toEqual([
      'New-Item -ItemType Directory -Force "$env:ProgramData\\hermod-agent" | Out-Null',
      `Set-Content -NoNewline "$env:ProgramData\\hermod-agent\\token" '${token}'`,
      'icacls "$env:ProgramData\\hermod-agent\\token" /inheritance:r /grant:r "SYSTEM:R" "Administrators:R"',
      '.\\hermod-agent.exe -service install -server hermod.example.com:PORT -token-file "$env:ProgramData\\hermod-agent\\token"',
      '.\\hermod-agent.exe -service start',
    ])
  })
})

describe('AgentToken', () => {
  it('switches the install steps to Windows', async () => {
    const user = userEvent.setup()
    render(<MantineProvider><AgentToken token={token} /></MantineProvider>)
    expect(screen.getByText(/sudo hermod-agent -service install/)).toBeInTheDocument()

    await user.click(screen.getByRole('radio', { name: 'Windows' }))
    expect(screen.getByText(/hermod-agent\.exe -service install/)).toBeInTheDocument()
    expect(screen.queryByText(/sudo hermod-agent/)).toBeNull()
    expect(screen.getByText(/Administrator PowerShell/)).toBeInTheDocument()
  })
})
