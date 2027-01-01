/** The ending of a translated field when none is set (genai.DefaultTranslationSuffix). */
export const DEFAULT_TRANSLATION_SUFFIX = '_translated'

/**
 * The fields an ai_translate step adds to the record: none when it replaces
 * the originals. Names are written without an `after.` or `source.` prefix,
 * as the engine writes them.
 */
export function translatedFields(config: Record<string, unknown>): string[] {
  if (config.replace === true || config.replace === 'true') return []
  const raw: unknown = config.fields
  const fields = Array.isArray(raw) ? raw.map(String) : typeof raw === 'string' ? raw.split(',') : []
  const suffix = String(config.suffix ?? '').trim() || DEFAULT_TRANSLATION_SUFFIX
  return fields
    .map((f) => f.trim().replace(/^source\./, '').replace(/^after\./, ''))
    .filter(Boolean)
    .map((f) => f + suffix)
}
