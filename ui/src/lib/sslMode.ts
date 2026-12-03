// The PostgreSQL sslmode values libpq (and caduceus) accept, in order of
// increasing protection.
export const SSL_MODES = ['disable', 'allow', 'prefer', 'require', 'verify-ca', 'verify-full'] as const;

const CANONICAL = new Set<string>(SSL_MODES);

// Spellings people type for "no TLS" and "TLS on". The SSL Mode field
// is free text (often a secret), so a connector can hold "disabled"; the
// driver refuses that, and the server reads it the same way
// (pgxutil.CanonicalSSLMode).
// An alias for "on" never maps to anything weaker than require.
const ALIASES: Record<string, string> = {
  disabled: 'disable',
  off: 'disable',
  false: 'disable',
  no: 'disable',
  none: 'disable',
  '0': 'disable',
  required: 'require',
  enabled: 'require',
  on: 'require',
  true: 'require',
  yes: 'require',
  '1': 'require',
};

/** The libpq sslmode `mode` means, or `mode` unchanged when it means none. */
export function canonicalSslMode(mode: string | undefined | null): string {
  const m = (mode ?? '').trim().toLowerCase();
  if (CANONICAL.has(m)) return m;
  return ALIASES[m] ?? (mode ?? '');
}
