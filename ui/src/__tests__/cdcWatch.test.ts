import { bytesText, cdcAttention, cdcBadge, cdcEngineOf, databaseLabel, entryFor, headline, inVHost, type CdcEntry, type CdcHolder } from '@/lib/cdcWatch'

const holder = (over: Partial<CdcHolder>): CdcHolder => ({
  kind: 'logical_slot', name: 'debezium_orders', state: 'unread', status: 'err', alert: true, hermod: false, orphan: false,
  held_bytes: 38.2 * 1024 ** 3, limit_bytes: 50 * 1024 ** 3, unread_seconds: 9 * 86400, left_seconds: -1,
  reason: 'No program has read this slot for 9 days.', ...over,
})

const entry = (over: Partial<CdcEntry>): CdcEntry => ({
  key: 'postgres|db:5432|orders', engine: 'postgres', checked_at: '2026-12-01T08:12:00Z',
  sources: [{ id: 'src-orders', name: 'orders-db', type: 'postgres', vhost: 'default' }],
  report: { engine: 'postgres', holders: [], unread: 0, behind: 0, held_bytes: 0, checked_at: '2026-12-01T08:12:00Z' },
  ...over,
})

describe('cdcWatch words', () => {
  it('says sizes the way the server does', () => {
    expect(bytesText(512)).toBe('512 B')
    expect(bytesText(38.2 * 1024 ** 3)).toBe('38.2 GB')
    expect(bytesText(150 * 1024 ** 3)).toBe('150 GB')
  })

  it('knows which sources it can watch', () => {
    expect(cdcEngineOf('postgres')).toBe('postgres')
    expect(cdcEngineOf('mssql')).toBe('sqlserver')
    expect(cdcEngineOf('mariadb')).toBe('mysql')
    expect(cdcEngineOf('mongodb')).toBe('mongodb')
    expect(cdcEngineOf('kafka')).toBeNull()
    // Only LogMiner reads the redo an archive area holds.
    expect(cdcEngineOf('oracle', { cdc_method: 'logminer' })).toBe('oracle')
    expect(cdcEngineOf('oracle', {})).toBeNull()
    expect(cdcEngineOf('oracle', { cdc_method: 'logminer', use_cdc: 'false' })).toBeNull()
  })

  it('names a database by its sources', () => {
    expect(databaseLabel(entry({}))).toBe('orders-db')
    const three = entry({ sources: ['a', 'b', 'c'].map((n) => ({ id: n, name: n, type: 'postgres', vhost: 'default' })) })
    expect(databaseLabel(three)).toBe('a (and 2 more sources)')
  })

  // The Home row and the alert must name a problem the same way, or a person
  // who got the alert cannot find it on Home.
  it('words a headline the same way the alert does', () => {
    expect(headline('orders-db', holder({}))).toBe('orders-db is holding 38.2 GB of change log nobody reads')
    expect(headline('sales-db', holder({ kind: 'capture_job', state: 'stopped', name: 'cdc.sales_capture' })))
      .toBe('sales-db: the SQL Server capture job is not running')
    expect(headline('orders-db', holder({ state: 'lost' }))).toBe('orders-db: replication slot "debezium_orders" can no longer be read')
    expect(headline('orders-db', holder({ state: 'behind', name: 'hermod_slot', held_bytes: 2.1 * 1024 ** 3 })))
      .toBe('orders-db: "hermod_slot" is behind, holding 2.1 GB of change log')
    expect(headline('orders-db', holder({ state: 'behind', held_bytes: 12 * 1024 ** 3, blocked_by: { kind: 'session', pid: 4242, open_seconds: 10800 } })))
      .toBe('orders-db: an open transaction keeps 12.0 GB of change log')
    expect(headline('orders-db', holder({ held_bytes: 0 }))).toBe('orders-db: "debezium_orders" keeps change log nobody reads')
    expect(headline('erp', holder({ kind: 'archive_area', state: 'filling', name: 'Recovery area', held_bytes: 90 * 1024 ** 3, limit_bytes: 100 * 1024 ** 3 })))
      .toBe('erp: the Oracle archive area is 90% full')
    expect(headline('erp', holder({ kind: 'archive_area', state: 'full', held_bytes: -1 }))).toBe('erp: Oracle cannot write its archived redo')
  })
})

describe('a flow about to lose its place', () => {
  const place = (over: Partial<CdcHolder>) =>
    holder({ kind: 'flow_place', name: 'orders-db', state: 'at_risk', status: 'warn', hermod: true, held_bytes: -1, left_seconds: 2 * 86400, ...over })

  // The same cases as TestPlaceHeadlines in internal/advisor/cdcwatch.
  it.each([
    [2 * 86400, 'at_risk', 'orders-db: changes not read yet start to be deleted in about 2 days'],
    [5 * 3600 + 1800, 'at_risk', 'orders-db: changes not read yet start to be deleted in about 5 hours'],
    [0, 'at_risk', 'orders-db: changes not read yet can be deleted at any moment'],
    [-1, 'at_risk', 'orders-db: changes not read yet may be deleted soon'],
    [-1, 'lost', 'orders-db: changes were deleted before they were read'],
  ] as const)('with %s seconds left and %s says so', (left_seconds, state, want) => {
    expect(headline('orders-db / other', place({ left_seconds, state }))).toBe(want)
  })

  it('reaches Home and the Connections badge', () => {
    const e = entry({ engine: 'mysql', report: { ...entry({}).report!, engine: 'mysql', holders: [place({})], behind: 1 } })
    expect(cdcAttention([e])[0]).toMatchObject({ tone: 'warn', title: 'orders-db: changes not read yet start to be deleted in about 2 days' })
    expect(cdcBadge(e)).toEqual({ tone: 'warn', label: 'Unread changes at risk' })
  })
})

describe('cdcAttention', () => {
  it('gives one Home row per database, worst problem first, opening its Diagnosis tab', () => {
    const e = entry({ report: { ...entry({}).report!, holders: [holder({}), holder({ name: 'old', status: 'warn', held_bytes: 1024 ** 3 })] } })
    const rows = cdcAttention([e])
    expect(rows).toHaveLength(1)
    expect(rows[0]).toMatchObject({
      key: 'cdc-postgres|db:5432|orders',
      tone: 'err',
      title: 'orders-db is holding 38.2 GB of change log nobody reads',
      action: { label: 'Review', to: '/sources/src-orders/edit', search: { tab: 'diagnosis' } },
    })
    expect(rows[0].detail).toBe('No program has read this slot for 9 days. 1 more problem on this database.')
  })

  it('stays quiet about what is fine or only worth a look', () => {
    const fine = entry({ report: { ...entry({}).report!, holders: [holder({ status: 'ok', alert: false }), holder({ status: 'warn', alert: false })] } })
    expect(cdcAttention([fine])).toEqual([])
  })

  it('does not raise a row for a database it could not reach', () => {
    // An unreachable database already shows as a failing flow or source; a
    // second row would say the same thing twice.
    expect(cdcAttention([entry({ report: undefined, error: 'connection refused' })])).toEqual([])
  })
})

describe('cdcBadge and entryFor', () => {
  const e = entry({ report: { ...entry({}).report!, holders: [holder({}), holder({ name: 'b' })], unread: 2 } })

  it('narrows to the virtual host picked', () => {
    expect(inVHost([e], 'all')).toEqual([e])
    expect(inVHost([e], 'default')).toEqual([e])
    expect(inVHost([e], 'other')).toEqual([])
    expect(inVHost(undefined, 'all')).toEqual([])
  })

  it('finds the entry a source is on', () => {
    expect(entryFor([e], 'src-orders')).toBe(e)
    expect(entryFor([e], 'other')).toBeUndefined()
  })

  it('badges a source with what needs attention on its database', () => {
    expect(cdcBadge(e)).toEqual({ tone: 'err', label: '2 change logs nobody reads' })
    const stopped = entry({ report: { ...entry({}).report!, holders: [holder({ kind: 'capture_job', state: 'stopped' })] } })
    expect(cdcBadge(stopped)).toEqual({ tone: 'err', label: 'Capture job stopped' })
    const behind = entry({ report: { ...entry({}).report!, holders: [holder({ state: 'behind', status: 'warn' })] } })
    expect(cdcBadge(behind)).toEqual({ tone: 'warn', label: 'Change capture behind' })
    const area = (state: 'filling' | 'full', status: 'warn' | 'err') =>
      cdcBadge(entry({ report: { ...entry({}).report!, holders: [holder({ kind: 'archive_area', state, status })] } }))
    expect(area('filling', 'warn')).toEqual({ tone: 'warn', label: 'Archive area filling up' })
    expect(area('full', 'err')).toEqual({ tone: 'err', label: 'Archive area full' })
    // "Behind" sends people to Hermod's sink; here the reader keeps up.
    const held = holder({ state: 'behind', status: 'warn', blocked_by: { kind: 'session', pid: 4242, open_seconds: 10800 } })
    const heldEntry = entry({ report: { ...entry({}).report!, holders: [held] } })
    expect(cdcBadge(heldEntry)).toEqual({ tone: 'warn', label: 'Open transaction keeps change log' })
    const both = entry({ report: { ...entry({}).report!, holders: [held, holder({ state: 'behind', status: 'warn' })] } })
    expect(cdcBadge(both)).toEqual({ tone: 'warn', label: 'Change capture behind' })
    expect(cdcBadge(entry({}))).toBeNull()
    expect(cdcBadge(undefined)).toBeNull()
  })
})
