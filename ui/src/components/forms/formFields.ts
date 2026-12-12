import type { FormFieldItem } from './FormLayoutBuilder';

const isField = (v: unknown): v is FormFieldItem =>
  typeof v === 'object' && v !== null && !Array.isArray(v) && typeof (v as { type?: unknown }).type === 'string';

/**
 * The form's fields as a source config holds them.
 *
 * A source's config is a string map on the server (hermod.StringMap), so the
 * list the builder saves comes back as its JSON text. Reading only arrays
 * opened every saved form empty, and saving it again erased its fields.
 */
export function formFieldsFromConfig(value: unknown): FormFieldItem[] {
  let list: unknown = value;
  if (typeof value === 'string') {
    if (!value.trim()) return [];
    try {
      list = JSON.parse(value);
    } catch {
      return [];
    }
  }
  return Array.isArray(list) ? list.filter(isField) : [];
}
