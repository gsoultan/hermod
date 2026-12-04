import { describe, expect, it } from 'vitest';
import { SSL_MODES, canonicalSslMode } from '@/lib/sslMode';
import { parseConnectionUrl } from '@/lib/connectionUrl';

// The SSL Mode field is free text. A connector saved with "disabled" sent
// sslmode=disabled, which the driver refuses, so Simulate and Test Connection
// failed with `sslmode "disabled" is not one of disable, allow, ...`.
describe('canonicalSslMode', () => {
  it('reads the spellings people type as the mode they mean', () => {
    expect(canonicalSslMode('disabled')).toBe('disable');
    expect(canonicalSslMode(' Disabled ')).toBe('disable');
    expect(canonicalSslMode('off')).toBe('disable');
    expect(canonicalSslMode('false')).toBe('disable');
    expect(canonicalSslMode('required')).toBe('require');
    expect(canonicalSslMode('true')).toBe('require');
  });

  it('keeps every canonical mode, whatever its case', () => {
    for (const value of SSL_MODES) {
      expect(canonicalSslMode(value.toUpperCase())).toBe(value);
    }
  });

  it('leaves a value it cannot read for the server to refuse', () => {
    expect(canonicalSslMode('maybe')).toBe('maybe');
  });

  it('cleans a pasted URL', () => {
    expect(parseConnectionUrl('postgres://u@h:5432/db?sslmode=disabled')?.sslmode).toBe('disable');
  });
});
