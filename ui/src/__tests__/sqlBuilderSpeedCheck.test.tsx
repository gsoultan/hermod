import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { http, HttpResponse } from 'msw'
import { describe, it, expect } from 'vitest'
import { server } from '../test/setupTests'
import { SQLQueryBuilder } from '@/components/forms/SQLQueryBuilder'
import type { SpeedCheck } from '@/lib/speedCheck'

const QUERY = "SELECT * FROM sales_line l WHERE date_trunc('day', l.created_at) = CURRENT_DATE - 1"
const REWRITTEN = "SELECT * FROM sales_line l WHERE (l.created_at >= (CURRENT_DATE - 1) AND l.created_at < (CURRENT_DATE - 1) + interval '1 day')"

const answer: SpeedCheck = {
  sql: QUERY, scans: [], tables: [], cost: 98_000, rewritten: REWRITTEN, rewritten_cost: 450,
  findings: [{
    rule: 'wrapped_column', severity: 'warn', table: 'public.sales_line',
    title: 'A function on the column stops index use on public.sales_line',
    detail: 'The index sales_line_created_idx on created_at cannot be used for that.',
    rewrite: "l.created_at >= (CURRENT_DATE - 1) AND l.created_at < (CURRENT_DATE - 1) + interval '1 day'",
  }],
}

function renderBuilder(sourceType = 'postgres') {
  return render(
    <MantineProvider>
      <SQLQueryBuilder type="source" sourceType={sourceType} config={{ type: sourceType, config: { host: 'db' } }} initialQuery={QUERY} />
    </MantineProvider>,
  )
}

describe('SQL builder speed check', () => {
  it('plans the statement, says how much less work the rewrite is, and applies it', async () => {
    let sent: any = null
    server.use(http.post('/api/sources/query/speed-check', async ({ request }) => {
      sent = await request.json()
      return HttpResponse.json(answer)
    }))
    renderBuilder()
    await userEvent.click(screen.getByRole('button', { name: 'Check speed' }))

    expect(await screen.findByText('A faster way to write it')).toBeInTheDocument()
    expect(sent).toEqual({ config: { type: 'postgres', config: { type: 'postgres', config: { host: 'db' } } }, query: QUERY })
    expect(screen.getByText(/about 217 times less work/)).toBeInTheDocument()
    expect(screen.getByText('Can improve')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Apply to the query' }))
    expect(screen.getByLabelText('SQL statement')).toHaveValue(REWRITTEN)
    expect(screen.getByText('The speed check replaced your statement.')).toBeInTheDocument()
    expect(screen.getByText('The statement changed since this check.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(screen.getByLabelText('SQL statement')).toHaveValue(QUERY)
  })

  it('shows why the statement could not be checked', async () => {
    server.use(http.post('/api/sources/query/speed-check', () =>
      HttpResponse.json({ error: 'the query could not be planned: relation "sales_line" does not exist' }, { status: 422 })))
    renderBuilder()
    await userEvent.click(screen.getByRole('button', { name: 'Check speed' }))
    expect(await screen.findByText('Could not check the statement')).toBeInTheDocument()
    expect(screen.getByText(/relation "sales_line" does not exist/)).toBeInTheDocument()
  })

  it('checks the statement by itself once the writer pauses, and points to the advice', async () => {
    let calls = 0
    server.use(http.post('/api/sources/query/speed-check', () => {
      calls++
      return HttpResponse.json({ ...answer, planned: true })
    }))
    renderBuilder()
    // Nobody clicked Check speed.
    expect(await screen.findByText('1 way to make this faster.', {}, { timeout: 4000 })).toBeInTheDocument()
    expect(calls).toBe(1)
    expect(screen.getByRole('tab', { name: /Speed \(1\)/ })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Show speed suggestions' }))
    expect(screen.getByRole('tab', { name: /Speed/, selected: true })).toBeInTheDocument()
    expect(screen.getByText('A faster way to write it')).toBeInTheDocument()
  })

  it('says nothing when there is nothing to improve', async () => {
    let calls = 0
    server.use(http.post('/api/sources/query/speed-check', () => {
      calls++
      return HttpResponse.json({
        sql: QUERY, scans: [], tables: [], cost: 8, planned: true,
        findings: [{ rule: 'small_table', severity: 'ok', title: 'Small table', detail: 'A full read is as quick.' }],
      } satisfies SpeedCheck)
    }))
    renderBuilder()
    await waitFor(() => expect(calls).toBe(1), { timeout: 4000 })
    expect(screen.queryByText(/to make this faster/)).not.toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Speed' })).toBeInTheDocument()
  })

  it('keeps a check that failed by itself out of the way', async () => {
    let calls = 0
    server.use(http.post('/api/sources/query/speed-check', () => {
      calls++
      return HttpResponse.json({ error: 'syntax error at end of input' }, { status: 422 })
    }))
    renderBuilder()
    await waitFor(() => expect(calls).toBe(1), { timeout: 4000 })
    await userEvent.click(screen.getByRole('tab', { name: 'Speed' }))
    expect(screen.queryByText('Could not check the statement')).not.toBeInTheDocument()
  })

  it('gives another database the advice its text earns, and says the plan was not read', async () => {
    server.use(http.post('/api/sources/query/speed-check', () => HttpResponse.json({
      sql: '', scans: null, tables: null, cost: 0, planned: false,
      findings: [{ rule: 'select_star', severity: 'info', title: 'Reads every column', detail: 'Name only the columns the flow needs.' }],
    } satisfies SpeedCheck)))
    renderBuilder('mysql')
    expect(await screen.findByText('1 way to make this faster.', {}, { timeout: 4000 })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('tab', { name: /Speed/ }))
    expect(screen.getByText('Reads every column')).toBeInTheDocument()
    expect(screen.getByText(/Index advice needs a PostgreSQL query plan/)).toBeInTheDocument()
  })

  it('says how a NOT EXISTS rewrite differs from the NOT IN it replaces', async () => {
    server.use(http.post('/api/sources/query/speed-check', () => HttpResponse.json({
      sql: QUERY, scans: [], tables: [], cost: 53_535_317, planned: true, rewritten: 'SELECT 1', rewritten_cost: 5784,
      findings: [{ rule: 'not_in_subquery', severity: 'warn', title: 'NOT IN (SELECT …) is slow', detail: 'Use NOT EXISTS.', rewrite: 'NOT EXISTS (SELECT 1)' }],
    } satisfies SpeedCheck)))
    renderBuilder()
    await userEvent.click(screen.getByRole('button', { name: 'Check speed' }))
    expect(await screen.findByText(/only when the subquery returns a NULL/)).toBeInTheDocument()
  })

  it('checks again on another connection, and drops the advice for the old one meanwhile', async () => {
    const hosts: string[] = []
    server.use(http.post('/api/sources/query/speed-check', async ({ request }) => {
      const body: any = await request.json()
      hosts.push(body.config.config.config.host)
      return HttpResponse.json({ ...answer, planned: true })
    }))
    const ui = (host: string) => (
      <MantineProvider>
        <SQLQueryBuilder type="source" sourceType="postgres" config={{ type: 'postgres', config: { host } }} initialQuery={QUERY} />
      </MantineProvider>
    )
    const { rerender } = render(ui('db-a'))
    expect(await screen.findByText('1 way to make this faster.', {}, { timeout: 4000 })).toBeInTheDocument()
    rerender(ui('db-b'))
    expect(screen.queryByText('1 way to make this faster.')).not.toBeInTheDocument()
    await waitFor(() => expect(hosts).toEqual(['db-a', 'db-b']), { timeout: 4000 })
  })
})
