import { describe, expect, it } from 'vitest'
import { typeLook } from '@/components/connections/connectionTypes'
import { connectionAddress } from '@/components/connections/connectionModel'
import { flowEnds, flowRates } from '@/pages/workflows/flowsModel'

describe('typeLook', () => {
  it('gives a known type its mark, colour and name', () => {
    expect(typeLook('postgres')).toEqual({ code: 'PG', color: '#336791', label: 'PostgreSQL' })
    expect(typeLook('MSSQL').code).toBe('MS')
  })
  it('gives an unknown type its first two letters on grey', () => {
    expect(typeLook('zeromq')).toEqual({ code: 'ZE', color: '#64748B', label: 'zeromq' })
    expect(typeLook(undefined).code).toBe('?')
  })
})

describe('connectionAddress', () => {
  it('reads host and port', () => {
    expect(connectionAddress({ type: 'postgres', config: { host: '10.0.4.21', port: 5432 } })).toBe('10.0.4.21:5432')
  })
  it('reads a URL without its credentials or its path', () => {
    expect(connectionAddress({ type: 'http', config: { url: 'https://user:secret@api.example.com/v1/hook?token=x' } })).toBe('api.example.com')
  })
  // A connection string carries the password. The list must never show it.
  it('reads the host of a connection string and never its password', () => {
    const out = connectionAddress({ type: 'postgres', config: { connection_string: 'postgres://app:hunter2@db.internal:5432/orders?sslmode=require' } })
    expect(out).toBe('db.internal:5432')
    expect(out).not.toContain('hunter2')
    const dsn = connectionAddress({ type: 'mysql', config: { dsn: 'app:hunter2@tcp(inventory.internal:3306)/inv' } })
    expect(dsn).toBe('inventory.internal:3306')
    expect(dsn).not.toContain('hunter2')
  })
  it('reads brokers, a bucket, an agent', () => {
    expect(connectionAddress({ type: 'kafka', config: { brokers: 'k1:9092,k2:9092' } })).toBe('k1:9092, k2:9092')
    expect(connectionAddress({ type: 's3', config: { bucket: 'lake' } })).toBe('s3://lake')
    expect(connectionAddress({ type: 'modbus', config: {} }, 'Line 2')).toBe('agent · Line 2')
  })
  it('says nothing it cannot read', () => {
    expect(connectionAddress({ type: 'stdout', config: {} })).toBe('—')
  })
})

describe('flowEnds', () => {
  const conns = {
    s1: { name: 'orders-db', type: 'postgres' },
    k1: { name: 'Warehouse', type: 'snowflake' },
    k2: { name: 'Audit', type: 'postgres' },
  }
  it('names the source and the sinks by their connections', () => {
    const ends = flowEnds({ nodes: [
      { id: 'a', type: 'source', ref_id: 's1' },
      { id: 'b', type: 'sink', ref_id: 'k1' },
      { id: 'c', type: 'sink', ref_id: 'k2' },
    ] }, conns)
    expect(ends.from).toEqual({ name: 'orders-db', type: 'postgres' })
    expect(ends.to).toEqual({ name: 'Warehouse', type: 'snowflake' })
    expect(ends.moreSinks).toBe(1)
  })
  it('falls back to the step label, then to a word for what is missing', () => {
    const ends = flowEnds({ nodes: [{ id: 'a', type: 'source', ref_id: 'gone', config: { label: 'Orders' } }] }, conns)
    expect(ends.from).toEqual({ name: 'Orders', type: undefined })
    expect(ends.to).toBeNull()
  })
})

describe('flowRates', () => {
  it('is the processed count gained per second between two readings', () => {
    const before = { at: 1000, processed: { a: 100, b: 50 } }
    const after = { at: 11000, processed: { a: 600, b: 50, c: 10 } }
    expect(flowRates(before, after)).toEqual({ a: 50, b: 0 })
  })
  it('has nothing to say from one reading, or after a counter reset', () => {
    expect(flowRates(null, { at: 1, processed: { a: 1 } })).toEqual({})
    expect(flowRates({ at: 0, processed: { a: 10 } }, { at: 1000, processed: { a: 2 } })).toEqual({})
  })
})

import { ago, rateText } from '@/pages/workflows/flowsModel'

describe('ago', () => {
  const now = 1_000_000_000
  it('says just now under ten seconds, then seconds, minutes, hours, yesterday', () => {
    expect(ago(now - 3_000, now)).toBe('just now')
    expect(ago(now - 42_000, now)).toBe('42 s ago')
    expect(ago(now - 12 * 60_000, now)).toBe('12 min ago')
    expect(ago(now - 3 * 3_600_000, now)).toBe('3 h ago')
    expect(ago(now - 30 * 3_600_000, now)).toBe('yesterday')
    expect(ago(now - 80 * 3_600_000, now)).toBe('3 days ago')
  })
  it('has a dash when there is nothing to date', () => {
    expect(ago(undefined, now)).toBe('—')
  })
})

describe('rateText', () => {
  it('is per second with thousands grouped, and a dash for none', () => {
    expect(rateText(1284)).toBe('1,284/s')
    expect(rateText(0)).toBe('0/s')
    expect(rateText(undefined)).toBe('—')
  })
})
