import { describe, expect, it } from 'vitest'
import { DEFAULT_STYLE, contrastPairs, contrastRatio, formStyleFromConfig, withTheme } from '@/components/forms/formStyle'

describe('form style', () => {
  it('measures contrast the WCAG way', () => {
    expect(contrastRatio('#000000', '#ffffff')).toBeCloseTo(21, 0)
    expect(contrastRatio('#ffffff', '#ffffff')).toBeCloseTo(1, 5)
    expect(contrastRatio('#777777', '#ffffff')).toBeCloseTo(4.48, 1)
  })

  it('flags a button whose text cannot be read on its colour', () => {
    const pairs = contrastPairs({ ...DEFAULT_STYLE, accent: '#facc15', button_text: '#ffffff' })
    expect(pairs.find((p) => p.what === 'Button text')!.ratio).toBeLessThan(4.5)
  })

  it('reads the saved style, as text or an object, over the defaults', () => {
    expect(formStyleFromConfig('{"theme":"dark"}').theme).toBe('dark')
    expect(formStyleFromConfig({ accent: '#7c3aed' }).accent).toBe('#7c3aed')
    expect(formStyleFromConfig('not json')).toEqual(DEFAULT_STYLE)
    expect(formStyleFromConfig(undefined)).toEqual(DEFAULT_STYLE)
  })

  it('takes a theme with its colours', () => {
    const dark = withTheme(DEFAULT_STYLE, 'dark')
    expect(dark).toMatchObject({ theme: 'dark', text: '#f9fafb', page: '#0b0f17' })
    expect(dark).not.toHaveProperty('card')
  })
})
