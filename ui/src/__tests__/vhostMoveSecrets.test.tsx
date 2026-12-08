import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { beforeEach, describe, expect, it } from 'vitest'
import { server, signInAs } from '../test/setupTests'
import { VHostMovePlan } from '@/pages/workflows/WorkflowEditor/components/VHostMovePlan'
import { MoveRefusedDialog } from '@/pages/workflows/WorkflowEditor/components/MoveRefusedDialog'
import { useVHostMoveStore } from '@/pages/workflows/WorkflowEditor/store/useVHostMoveStore'
import { keepSecretsQuery, refusedMove, secretOutcomes, type MovePlan } from '@/lib/vhostMove'

// A move used to be refused whenever the new vhost lacked a secret the flow
// reads, and the reason came as one long toast. The save now carries the
// secrets across, and Flow settings says what happens to each one first.

const plan: MovePlan = {
  from: 'Academic', to: 'Register',
  items: [],
  secrets: [
    { name: 'EMAIL_SALT', action: 'missing', read_by: ['Mask email'] },
    { name: 'POSTGRE_PORT', action: 'differs', remove_old: true, read_by: ['Training records'] },
    { name: 'POSTGRE_HOST', action: 'copy', remove_old: true, read_by: ['Training records'] },
    { name: 'POSTGRE_USER', action: 'copy', read_by: ['Training records'], used_by: ['Grades export', 'Course catalog'] },
    { name: 'SMTP_FROM', action: 'exists', read_by: ['Waiting approval mail'] },
    { name: 'SMTP_HOST', action: 'global', read_by: ['Waiting approval mail'] },
  ],
  problems: [{ kind: 'missing_secret', subject: 'EMAIL_SALT', message: 'EMAIL_SALT has no value in Academic or Register. Mask email reads it.' }],
}

let asked = 0
let put: { url: string; body: any } | null = null

function renderPlan() {
  return render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <VHostMovePlan workflowId="wf1" savedVHost="Academic" vhost="Register" onKeep={() => {}} nodes={[
          { id: 'mask', type: 'transformation', config: { salt: '{{secret.EMAIL_SALT}}' }, label: 'Mask email' },
        ]} />
      </QueryClientProvider>
    </MantineProvider>,
  )
}

beforeEach(() => {
  asked = 0
  put = null
  useVHostMoveStore.getState().reset()
  signInAs('Editor')
  server.use(
    http.post('/api/workflows/:id/vhost-move', () => {
      asked++
      return HttpResponse.json(plan)
    }),
    http.put('/api/vhosts/:vhost/secrets/:name', async ({ request }) => {
      put = { url: new URL(request.url).pathname, body: await request.json() }
      return HttpResponse.json({ name: 'EMAIL_SALT' })
    }),
  )
})

describe('the secrets in the move plan', () => {
  it('lists each secret with what happens to it, problems first and globals folded', async () => {
    renderPlan()
    const section = await screen.findByTestId('vhost-move-secrets')
    const rows = within(section).getAllByTestId('secret-row')
    expect(rows.map((r) => within(r).getByTestId('secret-name').textContent))
      .toEqual(['EMAIL_SALT', 'POSTGRE_PORT', 'POSTGRE_HOST', 'POSTGRE_USER', 'SMTP_FROM'])

    expect(within(rows[0]).getByText('Needs a value')).toBeInTheDocument()
    expect(within(rows[1]).getByText("Register's value differs")).toBeInTheDocument()
    expect(within(rows[2]).getByText('Moves')).toBeInTheDocument()
    expect(within(rows[3]).getByText('Copied')).toBeInTheDocument()
    expect(within(rows[3]).getByText(/Academic keeps it for Grades export and 1 more/)).toBeInTheDocument()
    expect(within(rows[4]).getByText('Already in Register')).toBeInTheDocument()
    expect(within(rows[0]).getByText(/Read by Mask email/)).toBeInTheDocument()
    expect(within(section).getByText(/1 global secret works everywhere/)).toBeInTheDocument()
    expect(within(section).queryByText('SMTP_HOST')).toBeNull()

    expect(within(section).getByText('1 needs a value')).toBeInTheDocument()
    expect(within(section).getByText('1 moves')).toBeInTheDocument()
    expect(within(section).getByText('1 copied')).toBeInTheDocument()

    // The missing secret is fixed in its row, not reported as a red alert.
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('adds the missing value to the new vhost from the row, then checks again', async () => {
    renderPlan()
    const section = await screen.findByTestId('vhost-move-secrets')
    const row = within(section).getAllByTestId('secret-row')[0]
    await userEvent.type(within(row).getByLabelText('Value for Register'), 's3cret')
    await userEvent.click(within(row).getByRole('button', { name: 'Add' }))
    await waitFor(() => expect(put).not.toBeNull())
    expect(put!.url).toBe('/api/vhosts/Register/secrets/EMAIL_SALT')
    expect(put!.body).toEqual({ value: 's3cret' })
    await waitFor(() => expect(asked).toBe(2))
  })

  it('offers to keep the old copy of a secret that would be removed', async () => {
    renderPlan()
    const section = await screen.findByTestId('vhost-move-secrets')
    const boxes = within(section).getAllByRole('checkbox', { name: 'Keep a copy in Academic' })
    // POSTGRE_PORT and POSTGRE_HOST would leave Academic; POSTGRE_USER stays anyway.
    expect(boxes).toHaveLength(2)
    await userEvent.click(boxes[1])
    expect(useVHostMoveStore.getState().keep).toEqual(['POSTGRE_HOST'])
    await userEvent.click(boxes[1])
    expect(useVHostMoveStore.getState().keep).toEqual([])
  })
})

describe('a save the server still refuses', () => {
  it('lists one secret per row', async () => {
    useVHostMoveStore.getState().setRefused(plan)
    render(<MantineProvider><MoveRefusedDialog /></MantineProvider>)
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText("Couldn't move the flow to Register")).toBeInTheDocument()
    expect(within(dialog).getByText('EMAIL_SALT')).toBeInTheDocument()
    expect(within(dialog).getByText('Read by Mask email')).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Close' }))
    expect(useVHostMoveStore.getState().refused).toBeNull()
  })

  it('finds the plan in the error the save threw', () => {
    const err = Object.assign(new Error('x'), { data: { error: 'x', vhost_move: plan } })
    expect(refusedMove(err)).toBe(plan)
    expect(refusedMove(Object.assign(new Error('x'), { data: { vhost_move: { ...plan, problems: [] } } }))).toBeNull()
    expect(refusedMove(new Error('plain'))).toBeNull()
  })
})

describe('the words', () => {
  it('asks the save to keep the ticked secrets', () => {
    expect(keepSecretsQuery([])).toBe('')
    expect(keepSecretsQuery(['A', 'B'])).toBe('?keep_secrets=A%2CB')
  })

  it('reports what happened to the secrets after the save', () => {
    const done: MovePlan = {
      ...plan,
      problems: [],
      secrets: [
        { name: 'POSTGRE_HOST', action: 'copy', remove_old: true, copied: true, removed: true },
        { name: 'POSTGRE_PASS', action: 'copy', remove_old: true, kept: true, copied: true },
        { name: 'POSTGRE_USER', action: 'copy', copied: true },
        { name: 'POSTGRE_PORT', action: 'differs', remove_old: true, removed: true },
        { name: 'SMTP_FROM', action: 'exists' },
        { name: 'API_KEY', action: 'copy', remove_old: true, copied: true, note: 'Training records started reading it' },
        { name: 'SMTP_HOST', action: 'global' },
      ],
    }
    expect(secretOutcomes(done)).toEqual([
      'Moved to Register: POSTGRE_HOST',
      'Copied to Register: POSTGRE_PASS, POSTGRE_USER, API_KEY',
      'Already in Register: POSTGRE_PORT, SMTP_FROM',
      'Removed from Academic: POSTGRE_PORT',
      'Kept in Academic: POSTGRE_PASS, API_KEY (Training records started reading it)',
    ])
  })
})

describe('the save', () => {
  it('turns a refused move into the list, and sends the kept secrets', async () => {
    const { saveExisting } = await import('@/pages/workflows/WorkflowEditor/hooks/useWorkflowMutations')
    let url = ''
    server.use(http.put('/api/workflows/:id', ({ request }) => {
      url = request.url
      return HttpResponse.json({ error: 'refused', vhost_move: plan }, { status: 400 })
    }))
    const err: any = await saveExisting(`/api/workflows/wf1${keepSecretsQuery(['POSTGRE_HOST'])}`, {}).catch((e) => e)
    expect(new URL(url).searchParams.get('keep_secrets')).toBe('POSTGRE_HOST')
    expect(useVHostMoveStore.getState().refused).toEqual(plan)
    // Shown as the list, so the mutation cache does not toast it again.
    expect(err.notified).toBe(true)
  })
})
