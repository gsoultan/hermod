import { describe, expect, it } from 'vitest'
import { formFieldsFromConfig } from '@/components/forms/formFields'

/**
 * The form builder's saved fields disappeared after a save.
 *
 * The builder hands the source config an array, but a source's config is a
 * string map on the server (hermod.StringMap), so the array is stored as its
 * JSON text. When the source was opened again, config.fields was that text,
 * the builder kept only arrays, and the saved form opened with no fields —
 * and saving it again overwrote the real fields with an empty list.
 */
describe('form fields from a source config', () => {
  const saved = [{ id: 'a', type: 'text', name: 'first_name', label: 'First name' }]

  it('reads the field list the server sends back as JSON text', () => {
    expect(formFieldsFromConfig(JSON.stringify(saved))).toEqual(saved)
  })
  it('keeps a list that has not been saved yet', () => {
    expect(formFieldsFromConfig(saved)).toEqual(saved)
  })
  it('treats nothing saved as no fields', () => {
    expect(formFieldsFromConfig(undefined)).toEqual([])
    expect(formFieldsFromConfig('')).toEqual([])
  })
  it('does not open text that is not a field list as fields', () => {
    expect(formFieldsFromConfig('{"a":1}')).toEqual([])
    expect(formFieldsFromConfig('[{"broken"')).toEqual([])
  })
  it('drops entries that are not fields', () => {
    expect(formFieldsFromConfig(JSON.stringify([null, 3, ...saved]))).toEqual(saved)
  })
})
