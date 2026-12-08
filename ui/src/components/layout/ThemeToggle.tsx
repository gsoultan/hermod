import { ActionIcon, Tooltip, useComputedColorScheme, useMantineColorScheme } from '@mantine/core';
import { IconMoon, IconSun } from '@tabler/icons-react';

/**
 * The light and dark switch, in the top header and in a flow's own header,
 * which takes the top header's place on flow pages.
 */
export function ThemeToggle({ size = 'lg' }: { size?: 'md' | 'lg' }) {
  const { toggleColorScheme } = useMantineColorScheme();
  const dark = useComputedColorScheme('dark') === 'dark';
  const label = dark ? 'Switch to light theme' : 'Switch to dark theme';
  return (
    <Tooltip label={label} withArrow transitionProps={{ duration: 0 }}>
      <ActionIcon variant="subtle" color="gray" size={size} onClick={() => toggleColorScheme()} aria-label={label}>
        {dark ? <IconSun size="1.1rem" stroke={1.6} /> : <IconMoon size="1.1rem" stroke={1.6} />}
      </ActionIcon>
    </Tooltip>
  );
}
