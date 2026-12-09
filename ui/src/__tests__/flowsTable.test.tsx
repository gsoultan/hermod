import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { describe, expect, it, vi } from 'vitest'
import { FlowsTable } from '@/components/flows/FlowsTable'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to, params, search: _s, ...rest }: any) => {
    const href = params ? Object.entries(params).reduce((p: string, [k, v]) => p.replace('$' + k, String(v)), to) : to
    return <a href={href} {...rest}>{children}</a>
  },
  useNavigate: () => () => {},
}))

const flows = [
  { id: 'f1', name: 'Orders to warehouse', active: true, status: 'running', total_processed: 10, total_lag: 0,
    nodes: [{ id: 'a', type: 'source', ref_id: 's1' }, { id: 'b', type: 'sink', ref_id: 'k1' }] },
  { id: 'f2', name: 'Invoices to ERP', active: false, status: '', nodes: [] },
]

function renderTable(props: Partial<React.ComponentProps<typeof FlowsTable>> = {}) {
  return render(
    <MantineProvider>
      <FlowsTable flows={flows as any} rates={{ f1: 1284 }} lastEvent={{ f1: 1_000_000 }} now={1_005_000} {...props} />
    </MantineProvider>,
  )
}

describe('the flows table', () => {
  // The route had a column of its own, and a long route kept its whole width
  // while the name shrank to "Mu…". Moved under the name it still crowded the
  // row, so the table shows no route at all: the name has the column.
  it('has name, status, throughput and last event columns, and no route', () => {
    renderTable()
    const table = screen.getByRole('table', { name: 'Flows' })
    const head = within(table).getAllByRole('columnheader').map((h) => h.textContent)
    expect(head).toEqual(expect.arrayContaining(['Name', 'Status', 'Throughput', 'Last event']))
    expect(head).not.toContain('Route')
    expect(within(table).queryByText('orders-db')).toBeNull()
    expect(within(table).queryByText('Warehouse')).toBeNull()
    expect(within(table).queryByText('No steps yet')).toBeNull()
  })

  it('shows one row per flow with its name, its state, its rate and when it last moved', () => {
    renderTable()
    const rows = within(screen.getByRole('table', { name: 'Flows' })).getAllByRole('row').slice(1)
    expect(rows).toHaveLength(2)
    const first = within(rows[0])
    expect(first.getByRole('link', { name: 'Orders to warehouse' })).toHaveAttribute('href', '/workflows/f1')
    expect(first.getByText('Running')).toBeInTheDocument()
    expect(first.getByText('1,284/s')).toBeInTheDocument()
    expect(first.getByText('just now')).toBeInTheDocument()
    expect(within(rows[1]).getByText('Off')).toBeInTheDocument()
  })

  it('keeps the detail line under the name when the page gives one', () => {
    renderTable({ detail: (f: any) => (f.id === 'f1' ? 'Virtual host prod' : null) })
    const nameCell = screen.getByRole('link', { name: 'Orders to warehouse' }).closest('td')!
    expect(within(nameCell).getByText('Virtual host prod')).toBeInTheDocument()
  })

  it('has a switch per flow only when it may turn them on and off', async () => {
    const onToggle = vi.fn()
    const { unmount } = renderTable()
    expect(screen.queryByRole('switch')).toBeNull()
    unmount()
    renderTable({ onToggle })
    await userEvent.click(screen.getByRole('switch', { name: 'Turn off Orders to warehouse' }))
    expect(onToggle).toHaveBeenCalledWith(expect.objectContaining({ id: 'f1' }))
  })

  it('lets a row be selected when the page offers selection', async () => {
    const onSelect = vi.fn()
    renderTable({ selection: { selected: [], onChange: onSelect } })
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select Orders to warehouse' }))
    expect(onSelect).toHaveBeenCalledWith(['f1'])
  })
})
