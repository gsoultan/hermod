import type { ReactNode } from 'react';
import { Group, Paper, Stack, Text, ThemeIcon } from '@mantine/core';

interface Props {
  icon: ReactNode;
  title: string;
  /** One line under the title: what the section decides. */
  hint?: ReactNode;
  children: ReactNode;
}

/**
 * One bordered group of the panmail sink's form. Sections keep related fields
 * together so a pair in a row is a pair in meaning, and the long guidance lives
 * once in the hint instead of under every field.
 */
export function PanmailSection({ icon, title, hint, children }: Props) {
  return (
    <Paper component="section" aria-label={title} withBorder radius="md" p={{ base: 'sm', sm: 'md' }}>
      <Group gap="sm" wrap="nowrap" align="flex-start" mb="md">
        <ThemeIcon variant="light" radius="md" size="md" aria-hidden>
          {icon}
        </ThemeIcon>
        <Stack gap={2} style={{ minWidth: 0 }}>
          <Text fw={600} size="sm">
            {title}
          </Text>
          {hint && (
            <Text size="xs" c="dimmed">
              {hint}
            </Text>
          )}
        </Stack>
      </Group>
      <Stack gap="md">{children}</Stack>
    </Paper>
  );
}
