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
const connections = { s1: { name: 'orders-db', type: 'postgres' }, k1: { name: 'Warehouse', type: 'snowflake' } }

function renderTable(props: Partial<React.ComponentProps<typeof FlowsTable>> = {}) {
  return render(
    <MantineProvider>
      <FlowsTable flows={flows as any} connections={connections} rates={{ f1: 1284 }} lastEvent={{ f1: 1_000_000 }} now={1_005_000} {...props} />
    </MantineProvider>,
  )
}

describe('the flows table', () => {
  // The route had a column of its own, and a long route kept its whole width
  // while the name shrank to "Mu…". It rides under the name now.
  it('has name, status, throughput and last event columns, with the route under the name', () => {
    renderTable()
    const table = screen.getByRole('table', { name: 'Flows' })
    const head = within(table).getAllByRole('columnheader').map((h) => h.textContent)
    expect(head).toEqual(expect.arrayContaining(['Name', 'Status', 'Throughput', 'Last event']))
    expect(head).not.toContain('Route')
    const nameCell = within(table).getByRole('link', { name: 'Orders to warehouse' }).closest('td')!
    expect(within(nameCell).getByText('orders-db')).toBeInTheDocument()
    expect(within(nameCell).getByText('Warehouse')).toBeInTheDocument()
  })

  it('shows one row per flow with its route by connection, its state, its rate and when it last moved', () => {
    renderTable()
    const rows = within(screen.getByRole('table', { name: 'Flows' })).getAllByRole('row').slice(1)
    expect(rows).toHaveLength(2)
    const first = within(rows[0])
    expect(first.getByRole('link', { name: 'Orders to warehouse' })).toHaveAttribute('href', '/workflows/f1')
    expect(first.getByText('orders-db')).toBeInTheDocument()
    expect(first.getByText('Warehouse')).toBeInTheDocument()
    expect(first.getByText('PG')).toBeInTheDocument()
    expect(first.getByText('Running')).toBeInTheDocument()
    expect(first.getByText('1,284/s')).toBeInTheDocument()
    expect(first.getByText('just now')).toBeInTheDocument()
    const second = within(rows[1])
    expect(second.getByText('Off')).toBeInTheDocument()
    expect(second.getByText('No steps yet')).toBeInTheDocument()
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
