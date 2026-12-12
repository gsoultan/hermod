import { Button, Center, Stack, Text, Title } from '@mantine/core';
import { forceIntoBuild } from '@/lib/appUpdate';

interface ChunkLoadFailedProps {
  /** Clears the service worker and its stores, then reloads. */
  force?: () => unknown;
}

/**
 * Shown when a page's code failed to load and the automatic reloads did not
 * help, as after an update. It is part of the entry bundle on purpose: the
 * error page and the layout are lazy chunks, and they fail to load the same
 * way, which left the router's bare "Something went wrong!" page.
 */
export function ChunkLoadFailed({ force = () => forceIntoBuild(null) }: ChunkLoadFailedProps) {
  return (
    <Center h="100vh" p="md">
      <Stack gap="sm" align="center" maw={420}>
        <Title order={3}>Hermod was updated</Title>
        <Text c="dimmed" ta="center">
          This page could not load the new version. Reload to use it.
        </Text>
        <Button onClick={() => void force()}>Reload</Button>
      </Stack>
    </Center>
  );
}
