/**
 * Typed reads of what a caught value carries.
 *
 * A `catch` binds `unknown`, and these code paths used to annotate it `any` to
 * reach `.message` or `.status`, which also let a typo through unchecked. Each
 * reader returns the field when the value has it, and undefined otherwise,
 * the same as reading it off `any` did, so `errorMessage(e) || 'fallback'`
 * behaves as `e?.message || 'fallback'` did.
 */

function field(e: unknown, key: string): unknown {
  return typeof e === 'object' && e !== null ? (e as Record<string, unknown>)[key] : undefined;
}

/** The value's message: an Error's, or any object's string `message`. */
export function errorMessage(e: unknown): string | undefined {
  const m = field(e, 'message');
  return typeof m === 'string' ? m : undefined;
}

/** The HTTP status apiFetch puts on the error it throws for a refused request. */
export function errorStatus(e: unknown): number | undefined {
  const s = field(e, 'status');
  return typeof s === 'number' ? s : undefined;
}

/** The parsed response body apiFetch puts on the error it throws. */
export function errorData(e: unknown): unknown {
  return field(e, 'data');
}

/** The error's name, such as 'AbortError'. */
export function errorName(e: unknown): string | undefined {
  const n = field(e, 'name');
  return typeof n === 'string' ? n : undefined;
}

/** A string field of the response body apiFetch puts on the error, such as its `error` or `hint`. */
export function errorBodyText(e: unknown, key: string): string | undefined {
  const v = field(errorData(e), key);
  return typeof v === 'string' ? v : undefined;
}
