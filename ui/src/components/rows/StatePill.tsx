import { Box, type BoxProps } from '@mantine/core';
import type { ReactNode } from 'react';

export type Tone = 'ok' | 'err' | 'warn' | 'off' | 'info';

const COLOR: Record<Tone, string> = {
  ok: 'var(--mantine-color-green-7)',
  err: 'var(--mantine-color-red-7)',
  warn: 'var(--mantine-color-orange-7)',
  off: 'var(--mantine-color-dimmed)',
  info: 'var(--mantine-color-indigo-6)',
};

interface StatePillProps extends BoxProps {
  tone: Tone;
  children: ReactNode;
  /** In a table: regular weight and muted words, only a failure in red; the dot keeps its colour. */
  quiet?: boolean;
}

/**
 * A dot and a few words. State colour is used for state only: green runs,
 * red fails, orange needs a look, grey is off.
 */
export function StatePill({ tone, children, quiet, ...rest }: StatePillProps) {
  const text = quiet && tone !== 'err' ? 'var(--mantine-color-text)' : COLOR[tone];
  return (
    <Box
      component="span"
      data-tone={tone}
      fz={quiet ? 13 : 'sm'}
      fw={quiet ? 400 : 600}
      style={{ display: 'inline-flex', alignItems: 'center', gap: quiet ? 7 : 6, color: text, whiteSpace: 'nowrap' }}
      {...rest}
    >
      <Box component="i" aria-hidden style={{ width: quiet ? 7 : 8, height: quiet ? 7 : 8, borderRadius: '50%', background: COLOR[tone], flex: 'none' }} />
      {children}
    </Box>
  );
}
