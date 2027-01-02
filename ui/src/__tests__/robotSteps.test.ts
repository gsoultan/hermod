import { describe, expect, it } from 'vitest'
import {
  hostList, importRecording, stepErrors, stepList,
} from '@/components/workflow/Transformation/configs/browser-robot/robotSteps'

const recording = (steps: unknown[]) => JSON.stringify({ title: 'Order', steps })

describe('importing a Chrome recording', () => {
  // What the Recorder panel exports: several ways to find each element, and
  // every value typed, the password included.
  const order = recording([
    { type: 'setViewport', width: 1200, height: 900 },
    { type: 'navigate', url: 'https://shop.example.com/login' },
    { type: 'click', selectors: [['aria/Email'], ['#email'], ['xpath///*[@id="email"]']] },
    { type: 'change', value: 'ann@example.com', selectors: [['aria/Email'], ['#email']] },
    { type: 'keyDown', key: 'Shift' },
    { type: 'change', value: 'hunter2hunter2', selectors: [['#password']] },
    { type: 'click', selectors: [['aria/Sign in'], ['button.login']] },
    { type: 'change', value: 'eu', selectors: [['select[name=region]']] },
    { type: 'click', selectors: [['aria/Save'], ['text/Save'], ['xpath///button[2]']] },
    { type: 'keyUp', key: 'Enter' },
  ])

  it('keeps the steps a robot can repeat, found by CSS when there is any', () => {
    const r = importRecording(order)
    expect(r.steps).toEqual([
      { action: 'goto', url: 'https://shop.example.com/login' },
      { action: 'click', selector: '#email' },
      { action: 'fill', selector: '#email', value: 'ann@example.com' },
      { action: 'fill', selector: '#password', value: '' },
      { action: 'click', selector: 'button.login' },
      { action: 'select', selector: 'select[name=region]', value: 'eu' },
      { action: 'click', selector: 'xpath///button[2]', submit: true },
    ])
    expect(r.hosts).toEqual(['shop.example.com'])
  })

  it('never brings in a typed password, and says so', () => {
    const r = importRecording(order)
    expect(JSON.stringify(r)).not.toContain('hunter2')
    expect(r.notes.join(' ')).toMatch(/Passwords were left out/)
    expect(r.notes.join(' ')).toMatch(/Step 7 is marked as the one that submits/)
  })

  it('looks inside a shadow root by its innermost part', () => {
    const r = importRecording(recording([{ type: 'click', selectors: [['shop-cart', 'button.buy']] }]))
    expect(r.steps).toEqual([{ action: 'click', selector: 'button.buy' }])
  })

  it('says what it left out', () => {
    const r = importRecording(recording([
      { type: 'navigate', url: 'https://a.example.com' },
      { type: 'customStep', name: 'x' },
      { type: 'click', frame: [0], selectors: [['#in-frame']] },
      { type: 'navigate', url: 'chrome://new-tab-page/' },
    ]))
    expect(r.steps).toHaveLength(1)
    expect(r.notes.join(' ')).toMatch(/"customStep" steps, steps inside a frame/)
  })

  it.each([['not json', 'not JSON'], ['{"a":1}', 'not a Chrome recording'], [recording([]), 'no steps']])(
    'refuses %s', (text, why) => expect(() => importRecording(text)).toThrow(why),
  )
})

describe('step rules', () => {
  it('reads steps kept as a list or as text', () => {
    const steps = [{ action: 'goto', url: 'https://a' }]
    expect(stepList(steps).steps).toEqual(steps)
    expect(stepList(JSON.stringify(steps)).steps).toEqual(steps)
    expect(stepList('[').error).toBeTruthy()
    expect(stepList(undefined)).toEqual({ steps: [] })
  })

  it('reads websites kept as a list or as text', () => {
    expect(hostList('a.com, b.com')).toEqual(['a.com', 'b.com'])
    expect(hostList(['a.com', 3])).toEqual(['a.com'])
  })

  it('flags what the engine refuses', () => {
    expect(stepErrors({ action: 'goto' })).toHaveProperty('url')
    expect(stepErrors({ action: 'click' })).toHaveProperty('selector')
    expect(stepErrors({ action: 'click', selector: '#a-{{.id}}' })).toHaveProperty('selector')
    expect(stepErrors({ action: 'press' })).toHaveProperty('key')
    expect(stepErrors({ action: 'read', selector: 'b' })).toHaveProperty('as')
    expect(stepErrors({ action: 'read', selector: 'b', as: '_x' })).toHaveProperty('as')
    expect(stepErrors({ action: 'wait', text: 'Saved' })).toEqual({})
    expect(stepErrors({ action: 'screenshot' })).toEqual({})
  })
})
