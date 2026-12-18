import { describe, expect, it } from 'vitest'
import { errorData, errorMessage, errorName, errorStatus } from '@/lib/errorFields'

describe('errorFields', () => {
  it('reads what apiFetch puts on the error it throws', () => {
    const e = Object.assign(new Error('nope'), { status: 409, data: { error: 'taken' } })
    expect(errorMessage(e)).toBe('nope')
    expect(errorStatus(e)).toBe(409)
    expect(errorData(e)).toEqual({ error: 'taken' })
    expect(errorName(e)).toBe('Error')
  })

  it('gives undefined for what is not there, as reading it off any did', () => {
    for (const v of [undefined, null, 'text', 42, {}]) {
      expect(errorMessage(v)).toBeUndefined()
      expect(errorStatus(v)).toBeUndefined()
      expect(errorData(v)).toBeUndefined()
    }
    expect(errorMessage(new Error('')) || 'fallback').toBe('fallback')
  })

  it('ignores a field of the wrong type', () => {
    expect(errorStatus({ status: '500' })).toBeUndefined()
    expect(errorMessage({ message: 7 })).toBeUndefined()
  })
})
