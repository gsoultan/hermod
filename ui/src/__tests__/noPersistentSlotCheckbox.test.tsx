import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { vi } from 'vitest'
import { SourceWizard } from '@/components/forms/SourceWizard'

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => () => {},
  Link: (props: any) => <button {...props} />,
}))

const noop = () => {}
const mutation = () => ({ mutate: noop, isPending: false, isError: false, error: null })

/**
 * The PostgreSQL source's Reliability step had a "Persistent Replication Slot"
 * checkbox that nothing read: slots were always kept. Unticking it promised a
 * slot dropped on every stop, which would lose every change made while the
 * flow was down. Hermod keeps its slots, so the checkbox is gone.
 */
describe('PostgreSQL reliability step', () => {
  it('offers no switch that would drop the replication slot on stop', async () => {
    const user = userEvent.setup()
    render(
      <MantineProvider>
        <SourceWizard {...({
          source: { name: 'orders', type: 'postgres', vhost: '/', worker_id: '', active: true,
            config: { host: 'db', port: '5432', user: 'u', password: 'p', dbname: 'd', tables: 't' } },
          isEditing: true, embedded: false, availableVHostsList: ['/'], workers: [],
          sourceTypes: [{ value: 'postgres', label: 'PostgreSQL', group: 'Databases' }],
          testMutation: mutation(), submitMutation: mutation(), testResult: null,
          setTestResult: noop, updateConfig: noop, handleSourceChange: noop, onCancel: noop,
          discoveredTables: [], discoveredDatabases: [], isFetchingTables: false, isFetchingDBs: false,
          fetchTables: noop, fetchDatabases: noop, handleFileUpload: noop, uploading: false,
          allSources: [], setShowSetup: noop,
        } as any)} />
      </MantineProvider>,
    )
    for (let i = 0; i < 4 && !screen.queryByText(/reliability settings/i); i++) {
      await user.click(screen.getByRole('button', { name: /next step/i }))
    }
    expect(screen.getByText(/reliability settings/i)).toBeInTheDocument()
    expect(screen.queryByText(/persistent replication slot/i)).toBeNull()
  })
})
