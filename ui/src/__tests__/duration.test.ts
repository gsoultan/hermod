import { describe, expect, it } from 'vitest'
import { durationError, humanDuration, joinDuration, parseDuration, retryWaits, splitDuration } from '@/utils/duration'

describe('duration', () => {
  it('reads what the server writes', () => {
    expect(parseDuration('100ms')).toBe(100)
    expect(parseDuration('5s')).toBe(5000)
    expect(parseDuration('1h30m')).toBe(5_400_000)
    expect(parseDuration('2d')).toBe(172_800_000)
    expect(parseDuration(' 1.5s ')).toBe(1500)
  })

  it('refuses a typo instead of guessing', () => {
    for (const bad of ['5', '5sec', 's5', '5 s', '1h-', 'abc', '']) {
      expect(parseDuration(bad), bad).toBeNull()
    }
  })

  // Setup is read with Go's time.ParseDuration, which has no days.
  it('refuses days where the server cannot read them', () => {
    expect(parseDuration('2d', false)).toBeNull()
    expect(durationError('2d', false)).toMatch(/ms, s, m or h/)
  })

  it('says what is wrong with a typo', () => {
    expect(durationError('5sec')).toBe('"5sec" is not a duration. Write a number and a unit: ms, s, m, h or d, such as 5s or 30m.')
    expect(durationError('30m')).toBeNull()
  })

  it('shows a stored value in the largest whole unit', () => {
    expect(splitDuration('90s')).toEqual({ value: 90, unit: 's' })
    expect(splitDuration('120s')).toEqual({ value: 2, unit: 'm' })
    expect(splitDuration('48h')).toEqual({ value: 2, unit: 'd' })
    expect(splitDuration('48h', false)).toEqual({ value: 48, unit: 'h' })
    expect(joinDuration({ value: 30, unit: 'm' })).toBe('30m')
  })

  it('reads a total as a short phrase', () => {
    expect(humanDuration(100)).toBe('100 ms')
    expect(humanDuration(6000)).toBe('6 s')
    expect(humanDuration(90_000)).toBe('1 min 30 s')
    expect(humanDuration(7_200_000)).toBe('2 h')
  })

  // The engine waits the base times the retry's number: 1 s, 2 s, 3 s.
  it('waits longer before each retry, as the engine does', () => {
    expect(retryWaits(4, 1000)).toEqual([1000, 2000, 3000])
    expect(retryWaits(1, 1000)).toEqual([])
  })
})
