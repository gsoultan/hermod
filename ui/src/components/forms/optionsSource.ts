/**
 * Where a choice field's options come from. The server loads them
 * (internal/forms/options): the page and its visitors never see the address,
 * the headers or the query, only the choices.
 */
export type OptionsSourceKind = 'static' | 'api' | 'database';

export interface OptionsSource {
  kind: OptionsSourceKind;
  url?: string;
  method?: 'GET' | 'POST';
  headers?: Record<string, string>;
  body?: string;
  items_path?: string;
  label_path?: string;
  value_path?: string;
  source_id?: string;
  query?: string;
  label_column?: string;
  value_column?: string;
  cache_seconds?: number;
}

export interface LoadedOption {
  value: string;
  label: string;
}

/** The connection types a form may query for its choices: SQL databases Hermod opens a pool for. */
export const OPTION_DB_TYPES = ['postgres', 'mysql', 'mariadb', 'mssql', 'sqlite', 'oracle'];

/** "Name: value" per line, as the headers box shows them. */
export function headersToText(headers?: Record<string, string>): string {
  return Object.entries(headers ?? {}).map(([k, v]) => `${k}: ${v}`).join('\n');
}

/** Reads the headers box back; a line with no colon or no name is dropped. */
export function headersFromText(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split('\n')) {
    const i = line.indexOf(':');
    if (i <= 0) continue;
    const name = line.slice(0, i).trim();
    if (name) out[name] = line.slice(i + 1).trim();
  }
  return out;
}

/** Whether a field's options are loaded rather than typed in. */
export const isLoaded = (s?: OptionsSource) => s?.kind === 'api' || s?.kind === 'database';

/** What the canvas shows in place of a loaded field's options. */
export function loadedSummary(s?: OptionsSource): string {
  if (s?.kind === 'api') return 'Options loaded from an API';
  if (s?.kind === 'database') return 'Options loaded from a database';
  return '';
}
