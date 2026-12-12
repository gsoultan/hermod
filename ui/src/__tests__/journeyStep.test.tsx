import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { JourneyStep } from '@/pages/workflows/traces/JourneyStep'

const step = {
  node_id: 'n1',
  timestamp: '2026-10-31T06:00:00Z',
  duration_ms: 4,
  before: { stage: 'in' },
  after: { stage: 'out' },
}

const renderStep = (compact: boolean) =>
  render(<MantineProvider><JourneyStep step={step} nodeName="Orders" compact={compact} /></MantineProvider>)

describe('JourneyStep', () => {
  it('shows input and output side by side when there is room', () => {
    renderStep(false)
    expect(screen.getByText('Input')).toBeInTheDocument()
    expect(screen.getByText('Output')).toBeInTheDocument()
    expect(screen.getByText(/"stage": "in"/)).toBeInTheDocument()
    expect(screen.getByText(/"stage": "out"/)).toBeInTheDocument()
  })

  // On a phone the two payloads stacked made each step three screens tall.
  it('on a phone shows one payload at a time, output first', async () => {
    renderStep(true)
    expect(screen.getByRole('radiogroup', { name: /input or output/i })).toBeInTheDocument()
    expect(screen.getByText(/"stage": "out"/)).toBeInTheDocument()
    expect(screen.queryByText(/"stage": "in"/)).not.toBeInTheDocument()
    await userEvent.click(screen.getByText('Input'))
    expect(screen.getByText(/"stage": "in"/)).toBeInTheDocument()
    expect(screen.queryByText(/"stage": "out"/)).not.toBeInTheDocument()
  })

  // The step reads as its name and how long it took, in sentence case, with
  // the internal id kept small beside it; it used to say "Node: Orders" above
  // an uppercase "INPUT / BEFORE".
  it('names the step plainly and keeps its internal id', () => {
    renderStep(false)
    expect(screen.getByText('Orders')).toBeInTheDocument()
    expect(screen.queryByText(/^Node:/)).not.toBeInTheDocument()
    expect(screen.queryByText('INPUT / BEFORE')).not.toBeInTheDocument()
    expect(screen.getByText('n1')).toBeInTheDocument()
    expect(screen.getByText('4 ms')).toBeInTheDocument()
  })

  // A step that took minutes said so in milliseconds: "282188 ms".
  it('says how long a long step took in minutes', () => {
    render(
      <MantineProvider>
        <JourneyStep step={{ ...step, duration_ms: 282_188 }} nodeName="Orders" compact={false} />
      </MantineProvider>,
    )
    expect(screen.getByText('4m 42s')).toBeInTheDocument()
  })

  // A failed step with a diagnosis shows it laid out, not the raw sentence.
  it('lays out a failed step\'s diagnosis instead of its raw error', () => {
    render(
      <MantineProvider>
        <JourneyStep
          step={{ ...step, error: 'db_lookup: long sentence', diagnosis: { kind: 'no_answer', headline: 'The database did not answer',
            steps: [{ kind: 'check_database', title: 'Check that the database and PgBouncer are up' }] } }}
          nodeName="Orders" compact={false} editorHref="/workflows/wf/edit"
        />
      </MantineProvider>,
    )
    expect(screen.getByText('The database did not answer')).toBeInTheDocument()
    expect(screen.getByText('Check that the database and PgBouncer are up')).toBeInTheDocument()
    expect(screen.queryByText('Processing Error')).not.toBeInTheDocument()
  })
})
