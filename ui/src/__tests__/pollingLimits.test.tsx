import { render, screen } from '@testing-library/react'
import { MantineProvider } from '@mantine/core'
import { DatabaseSourceConfig } from '@/components/workflow/Source/DatabaseSourceConfig'
import { SourceSetupInstructions } from '@/components/workflow/Source/SourceSetupInstructions'
import { pollingLimits, pollsForRows } from '@/lib/polling'

const titles = (type: string, config: Record<string, string> = { id_field: 'id' }) => pollingLimits({ type, config }).map((l) => l.title)

describe('pollingLimits', () => {
  it('knows which sources poll for rows rather than read a change log', () => {
    for (const type of ['mariadb', 'yugabyte', 'db2', 'cassandra', 'scylladb', 'sqlite', 'clickhouse', 'oracle']) {
      expect(pollsForRows({ type, config: {} })).toBe(true)
    }
    for (const type of ['postgres', 'mysql', 'mssql', 'mongodb', 'kafka']) {
      expect(pollsForRows({ type, config: {} })).toBe(false)
    }
    expect(pollsForRows({ type: 'oracle', config: { cdc_method: 'logminer' } })).toBe(false)
  })

  it('says updates and deletes are never seen, and what does see them', () => {
    const limit = (type: string) => pollingLimits({ type, config: { id_field: 'id' } }).find((l) => /Updates and deletes/.test(l.title))
    expect(limit('mariadb')?.detail).toMatch(/MySQL source type/)
    expect(limit('oracle')?.detail).toMatch(/LogMiner/)
    expect(limit('yugabyte')?.detail).not.toMatch(/MySQL|LogMiner/)
  })

  it('warns that rows committed out of order are skipped, where that can happen', () => {
    for (const type of ['mariadb', 'yugabyte', 'db2', 'oracle', 'clickhouse']) expect(titles(type)).toContain('A row that arrives late is skipped')
    // SQLite has one writer at a time, so ids commit in order; it reuses
    // the ids of deleted rows instead.
    expect(titles('sqlite')).not.toContain('A row that arrives late is skipped')
    expect(titles('sqlite')).toContain('A reused row number is skipped')
  })

  it('warns that Cassandra and ScyllaDB cannot be read in order', () => {
    for (const type of ['cassandra', 'scylladb']) expect(titles(type)).toContain('Rows are not read in order')
  })

  it('puts a missing ID field first: the source never gets past one row', () => {
    const [first] = pollingLimits({ type: 'mariadb', config: {} })
    expect(first).toMatchObject({ severe: true, title: 'No ID field is set' })
    expect(titles('sqlite', {})).not.toContain('No ID field is set')
  })

  it('says a second table waits behind the first while no ID field is set', () => {
    // Every read starts at the first table, which always has a row again.
    expect(pollingLimits({ type: 'mariadb', config: {} })[0].detail).toMatch(/other tables wait/)
  })

  it('warns that rows already in the table can be skipped', () => {
    for (const type of ['mariadb', 'yugabyte', 'db2', 'oracle', 'clickhouse']) expect(titles(type)).toContain('Rows from before the first read can be skipped')
    // SQLite starts at row number 0.
    expect(titles('sqlite')).not.toContain('Rows from before the first read can be skipped')
  })

  it('has nothing to say about a source that does not poll', () => {
    expect(pollingLimits({ type: 'mysql', config: {} })).toEqual([])
    // Switched off, it reads nothing by itself, so it misses nothing either.
    expect(pollingLimits({ type: 'mariadb', config: { use_cdc: 'false' } })).toEqual([])
  })
})

const form = (type: string, config: Record<string, string>) =>
  render(
    <MantineProvider>
      <DatabaseSourceConfig type={type} config={config} updateConfig={vi.fn()} />
    </MantineProvider>,
  )

describe('the form of a source that polls', () => {
  it.each(['mariadb', 'yugabyte', 'cassandra', 'clickhouse'])('warns on %s and asks for the ID field it reads by', (type) => {
    form(type, { use_cdc: 'true', id_field: 'id' })
    expect(screen.getByText('This source polls for new rows, so it can miss changes')).toBeInTheDocument()
    // The field used to appear only with the switch off, when it is not read.
    expect(screen.getByLabelText(/Incremental ID Field/)).toHaveValue('id')
    expect(screen.getByLabelText(/Poll Interval/)).toBeInTheDocument()
  })

  it('warns on SQLite, which reads by row number and has no ID field', () => {
    form('sqlite', { use_cdc: 'true' })
    expect(screen.getByText('This source polls for new rows, so it can miss changes')).toBeInTheDocument()
    expect(screen.queryByLabelText(/Incremental ID Field/)).toBeNull()
  })

  it('warns on Oracle only while it polls', () => {
    const { unmount } = form('oracle', { use_cdc: 'true' })
    expect(screen.getByText('This source polls for new rows, so it can miss changes')).toBeInTheDocument()
    unmount()
    form('oracle', { use_cdc: 'true', cdc_method: 'logminer' })
    expect(screen.queryByText('This source polls for new rows, so it can miss changes')).toBeNull()
  })

  it('says that switched off it reads nothing by itself', () => {
    form('mariadb', { use_cdc: 'false' })
    expect(screen.getByText(/Switched off, Hermod reads nothing from these tables by itself/)).toBeInTheDocument()
    expect(screen.queryByLabelText(/Incremental ID Field/)).toBeNull()
  })

  it.each(['incremental', 'logminer'])('asks for no ID field on Oracle with %s when switched off', (cdc_method) => {
    form('oracle', { use_cdc: 'false', cdc_method })
    expect(screen.getByText(/Switched off, Hermod reads nothing from these tables by itself/)).toBeInTheDocument()
    expect(screen.queryByLabelText(/Incremental ID Field/)).toBeNull()
  })

  it('leaves a source that reads a change log alone', () => {
    form('mysql', { use_cdc: 'true' })
    expect(screen.queryByText('This source polls for new rows, so it can miss changes')).toBeNull()
    expect(screen.queryByLabelText(/Incremental ID Field/)).toBeNull()
  })
})

describe('the setup notes of a source that polls', () => {
  // They used to ask for a binlog, a replication slot or a CDC log table,
  // none of which these sources read.
  it.each(['mariadb', 'yugabyte', 'cassandra', 'scylladb', 'clickhouse'])('do not ask %s for a change log it never reads', (type) => {
    const { container } = render(
      <MantineProvider>
        <SourceSetupInstructions sourceType={type} useCDCChecked config={{}} updateConfig={() => {}} />
      </MantineProvider>,
    )
    expect(container).not.toHaveTextContent(/binlog|wal_level|log-bin|cdc = true|CDC log tables|specialized engines/)
    expect(container).toHaveTextContent(/whose ID is above the last one seen/)
  })

  it('name the grants the Oracle archive space warning needs', () => {
    const { container } = render(
      <MantineProvider>
        <SourceSetupInstructions sourceType="oracle" useCDCChecked config={{ cdc_method: 'logminer' }} updateConfig={() => {}} />
      </MantineProvider>,
    )
    expect(container).toHaveTextContent('V_$RECOVERY_FILE_DEST')
    expect(container).toHaveTextContent('V_$ARCHIVE_DEST')
  })
})
