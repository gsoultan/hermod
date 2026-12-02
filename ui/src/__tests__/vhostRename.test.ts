import { describe, expect, it } from 'vitest'
import { followingLinks, renameLine, waitingRenames, type Link, type VHostRename } from '@/lib/environments'

const link = (over: Partial<Link>): Link => ({
  id: 'l1', name: 'Production', url: 'https://prod', vhost: 'orders', target_vhost: 'orders', created_by: 'gembit',
  created_at: '2026-12-01T00:00:00Z', ...over,
} as Link)

describe('vhost rename helpers', () => {
  it('asks only the links whose vhost has the same name there to follow', () => {
    const links = [
      link({ id: 'same' }),
      link({ id: 'different', target_vhost: 'orders-prod' }),
      link({ id: 'pending', pending: true }),
      link({ id: 'other', vhost: 'billing', target_vhost: 'billing' }),
      link({ id: 'older', target_vhost: '' }),
    ]
    expect(followingLinks(links, 'orders').map((l) => l.id)).toEqual(['same'])
  })

  // A second rename before the first landed: the link still points at the old
  // name there, but its unsettled rename names the vhost as it is here now.
  it('keeps following a vhost renamed again before the first rename landed', () => {
    const l = link({ vhost: 'sales', target_vhost: 'orders', rename: { to: 'sales', status: 'pending', at: '' } })
    expect(followingLinks([l], 'sales')).toHaveLength(1)
    const declined = link({ vhost: 'sales', target_vhost: 'orders', rename: { to: 'sales', status: 'declined', at: '' } })
    expect(followingLinks([declined], 'sales')).toHaveLength(0)
  })

  it('lists only the renames still waiting, oldest first', () => {
    const r = (id: string, status: VHostRename['status'], created_at: string) =>
      ({ id, status, created_at, peer_id: 'p', from_env: 'Staging', from: 'orders', to: 'sales' }) as VHostRename
    expect(waitingRenames([r('b', 'waiting', '2026-12-02'), r('x', 'renamed', '2026-12-01'), r('a', 'waiting', '2026-12-01')])
      .map((x) => x.id)).toEqual(['a', 'b'])
    expect(waitingRenames(undefined)).toEqual([])
  })

  it('says what happens next for every state', () => {
    expect(renameLine({ to: 'sales', status: 'pending', at: '' }, 'Production')).toContain('keeps trying')
    expect(renameLine({ to: 'sales', status: 'waiting', at: '' }, 'Production')).toContain('waits for an administrator')
    expect(renameLine({ to: 'sales', status: 'renamed', at: '', decided_by: 'ana' }, 'Production'))
      .toBe('Renamed to sales on Production by ana.')
    expect(renameLine({ to: 'sales', status: 'declined', at: '' }, 'Production')).toContain('keeps its name')
    expect(renameLine({ to: 'sales', status: 'refused', at: '', reason: 'name taken' }, 'Production'))
      .toBe('Not renamed on Production: name taken')
  })
})
