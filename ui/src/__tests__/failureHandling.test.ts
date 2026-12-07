import { describe, expect, it } from 'vitest'
import {
  failureSummary, failureTimeline, isChangeStream, reconnectWaits, sinkRetryOverride,
} from '@/pages/workflows/WorkflowEditor/utils/failureHandling'

describe('failure handling', () => {
  // Four tries a second apart wait 1 s, 2 s and 3 s: about 6 s in all.
  it('says what happens after the last try, in the words of the design', () => {
    expect(failureSummary('dead_letter', 4, '1s')).toBe('Gives up after about 6 s, keeps it on Dead Letters, and the source moves on.')
    expect(failureSummary('leave_on_source', 4, '1s')).toBe(
      'Gives up after about 6 s and leaves it on the source to come back after a restart. Later messages still go through.')
    expect(failureSummary('pause', 4, '1s')).toBe('Gives up after about 6 s and pauses the workflow. Nothing after it is written, so order is kept.')
  })

  it('lays out each try and the wait before the next', () => {
    expect(failureTimeline(3, '1s').map((s) => s.label)).toEqual(['Try 1', 'wait 1 s', 'Try 2', 'wait 2 s', 'Try 3'])
  })

  // use_cdc is opt-out on a database source; a webhook has no change stream.
  it('knows a change stream from other sources', () => {
    expect(isChangeStream({ type: 'postgres', config: {} })).toBe(true)
    expect(isChangeStream({ type: 'postgres', config: { use_cdc: 'false' } })).toBe(false)
    expect(isChangeStream({ type: 'webhook', config: {} })).toBe(false)
  })

  it('names a sink that keeps its own retry settings', () => {
    expect(sinkRetryOverride({ max_retries: '3', retry_interval: '1s' })).toBe('3 tries, 1s wait')
    expect(sinkRetryOverride({})).toBeNull()
  })

  it('lists a source reconnect waits', () => {
    expect(reconnectWaits({ reconnect_intervals: '30s, 1m,5m' })).toEqual(['30s', '1m', '5m'])
    expect(reconnectWaits({})).toEqual([])
  })
})
