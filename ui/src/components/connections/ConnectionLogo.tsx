import { Box, Text } from '@mantine/core';
import type { ReactNode } from 'react';
import { typeLook } from './connectionTypes';

/** A connection type as a small two-letter mark: PG, MY, KF. */
export function ConnectionLogo({ type }: { type?: string }) {
  const look = typeLook(type);
  return (
    <Box component="span" className="hermod-logo" style={{ background: look.color }} title={look.label} aria-hidden>
      {look.code}
    </Box>
  );
}

/** A connection as its mark and its name, as a route's two ends show it. */
export function Endpoint({ type, name, strong }: { type?: string; name: ReactNode; strong?: boolean }) {
  return (
    <Box component="span" className="hermod-endpoint">
      <ConnectionLogo type={type} />
      <Text component="span" inherit fw={strong ? 500 : undefined} c={strong ? 'var(--mantine-color-text)' : undefined} truncate="end">{name}</Text>
    </Box>
  );
}
