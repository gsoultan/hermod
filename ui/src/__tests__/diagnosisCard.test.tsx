import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { DiagnosisCard } from '@/components/diagnosis/DiagnosisCard'
import { diagnosisHint, type Diagnosis } from '@/lib/diagnosis'

// Reported Nov 2026: a timed-out DB Lookup showed one 2,600-character sentence
// joining the verdict, the evidence, five index proposals and the driver's
// cause. The card lays the same diagnosis out: what happened, the evidence,
// and what to do, with each index's SQL on its own to copy.

const RAW = "db_lookup: the time went on the lookup's own query: ... timeout: context deadline exceeded"

const wrapped = (table: string, col: string, sql: string, defeats?: string[]) => ({
  rule: 'wrapped_column', severity: 'warn' as const, table, title: `A function on the column stops index use on ${table}`,
  expr: `TRIM(BOTH FROM lower((${col})::text))`, defeats, proposal: sql,
})

const diagnosis: Diagnosis = {
  kind: 'slow_query',
  headline: "The lookup's own query was too slow",
  summary: "It ran past this step's 30s time limit while the database was answering normally.",
  facts: [
    { label: 'Database', value: 'Database answered in 3ms', state: 'ok' },
    { label: "Hermod's connections", value: '6 of 20 connections busy', state: 'ok' },
    { label: 'Query plan', value: '3 full table scans', state: 'warn' },
  ],
  steps: [
    { kind: 'edit_query', best: true, title: 'Compare the plain columns', detail: 'The query compares TRIM(lower(col)) ...' },
    {
      kind: 'create_index', alternative: true, title: 'Add 3 indexes that match the query', detail: 'Run them yourself.',
      findings: [
        wrapped('etl.IV', '"DocNo"', 'CREATE INDEX CONCURRENTLY a ON etl."IV" (x);', ['idx_etl_iv_doc_no on "DocNo"']),
        wrapped('etl.IV', '"Branch"', 'CREATE INDEX CONCURRENTLY b ON etl."IV" (y);'),
        wrapped('public.sales_orders', 'doc_no', 'CREATE INDEX CONCURRENTLY c ON public.sales_orders (z);'),
      ],
    },
    { kind: 'raise_time_limit', title: 'Raise the time limit only if the query is meant to be this slow' },
  ],
  details: [{ label: 'Time limit', value: '30s' }, { label: 'Database ping', value: '3ms' }],
}

function renderCard(props: Partial<Parameters<typeof DiagnosisCard>[0]> = {}) {
  return render(
    <MantineProvider>
      <DiagnosisCard diagnosis={diagnosis} error={RAW} editorHref="/workflows/wf-1/edit" {...props} />
    </MantineProvider>,
  )
}

describe('DiagnosisCard', () => {
  it('leads with what happened and the evidence, not the raw error', () => {
    renderCard()
    expect(screen.getByText("The lookup's own query was too slow")).toBeInTheDocument()
    for (const fact of ['Database answered in 3ms', '6 of 20 connections busy', '3 full table scans']) {
      expect(screen.getByText(fact)).toBeInTheDocument()
    }
    // The raw error is there, but behind Technical details.
    expect(screen.queryByText(RAW)).not.toBeInTheDocument()
  })

  it('numbers what to do, marks the best fix, and marks the alternative', () => {
    renderCard()
    const steps = screen.getAllByRole('listitem', { name: /step/i })
    expect(steps).toHaveLength(3)
    expect(within(steps[0]).getByText('Best fix')).toBeInTheDocument()
    expect(screen.getByText(/if the query has to stay as it is/i)).toBeInTheDocument()
    expect(within(steps[0]).getByRole('link', { name: /open this step in the editor/i })).toHaveAttribute('href', '/workflows/wf-1/edit')
  })

  it('gives each index its own SQL to copy, grouped by table, and offers to copy them all', async () => {
    renderCard()
    expect(screen.getAllByRole('button', { name: /copy the sql for this index/i })).toHaveLength(3)
    expect(screen.getByRole('button', { name: /copy all 3/i })).toBeInTheDocument()
    expect(screen.getByText('etl.IV')).toBeInTheDocument()
    expect(screen.getByText('public.sales_orders')).toBeInTheDocument()
    expect(screen.getByText('idx_etl_iv_doc_no')).toBeInTheDocument()
    expect(screen.getAllByText(/cannot be used while the query wraps this column/i)).toHaveLength(1)
  })

  it('shows the figures and the full error when Technical details is opened', async () => {
    renderCard()
    await userEvent.click(screen.getByRole('button', { name: /technical details/i }))
    expect(screen.getByText(RAW)).toBeInTheDocument()
    expect(screen.getByText('Time limit')).toBeInTheDocument()
  })

  it('offers no editor link when there is no editor to open', () => {
    renderCard({ editorHref: undefined })
    expect(screen.queryByRole('link', { name: /open this step in the editor/i })).not.toBeInTheDocument()
  })

  it('sums a dead letter up in one line', () => {
    expect(diagnosisHint(diagnosis)).toBe('3 fixes suggested')
    expect(diagnosisHint({ kind: 'no_answer', headline: 'x', steps: [{ kind: 'check_database', title: 'Check the database' }] }))
      .toBe('Check the database')
  })
})
