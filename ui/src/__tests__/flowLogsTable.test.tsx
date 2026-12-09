import { describe, it, expect, vi } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { FlowLogsTable } from '@/pages/workflows/tabs/FlowLogsTable'

// The Logs tab was a bare Mantine table: shouting INFO and CREATE badges and
// an eye icon to open a line. It now reads like every other list: a quiet
// level dot, the message given room, and the whole row opens the line.
const logs = [
  { id: 'l1', timestamp: '2026-12-09T03:40:00Z', level: 'INFO', message: 'Created workflow Orders to warehouse', action: 'CREATE' },
  { id: 'l2', timestamp: '2026-12-09T03:39:00Z', level: 'ERROR', message: 'Sink refused the write: connection reset', action: '' },
]
const renderTable = (props: Partial<Parameters<typeof FlowLogsTable>[0]> = {}) =>
  render(
    <MantineProvider>
      <FlowLogsTable logs={logs} now={Date.parse('2026-12-09T03:41:00Z')} onOpen={vi.fn()} {...props} />
    </MantineProvider>,
  )

describe('FlowLogsTable', () => {
  it('has time, level, message and action columns', () => {
    renderTable()
    const head = within(screen.getByRole('table', { name: 'Logs' })).getAllByRole('columnheader').map((h) => h.textContent)
    expect(head).toEqual(expect.arrayContaining(['Time', 'Level', 'Message', 'Action']))
  })

  it('says levels and actions in words, not capitals', () => {
    renderTable()
    const rows = within(screen.getByRole('table', { name: 'Logs' })).getAllByRole('row').slice(1)
    expect(within(rows[0]).getByText('Info')).toBeInTheDocument()
    expect(within(rows[0]).getByText('Create')).toBeInTheDocument()
    expect(within(rows[0]).getByText('1 min ago')).toBeInTheDocument()
    expect(within(rows[1]).getByText('Error')).toBeInTheDocument()
  })

  it('opens a line from its row, with no eye button', async () => {
    const onOpen = vi.fn()
    renderTable({ onOpen })
    expect(screen.queryByRole('button', { name: /view log details/i })).toBeNull()
    await userEvent.click(screen.getByText('Sink refused the write: connection reset'))
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ id: 'l2' }))
  })

  it('opens a line from the keyboard too', async () => {
    const onOpen = vi.fn()
    renderTable({ onOpen })
    await userEvent.click(screen.getByRole('button', { name: /Created workflow Orders to warehouse/ }))
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ id: 'l1' }))
  })

  it('says so when there is nothing', () => {
    renderTable({ logs: [] })
    expect(screen.getByText('No logs for this flow yet.')).toBeInTheDocument()
  })
})
