import { Anchor, Button, Group, Modal, Stack, Text } from '@mantine/core';
import { useVHostMoveStore } from '../store/useVHostMoveStore';

/**
 * Shown when the server still refuses a move, for example because a secret was
 * deleted between the plan and the save: one row per secret, in place of the
 * long error toast.
 */
export function MoveRefusedDialog() {
  const refused = useVHostMoveStore((s) => s.refused);
  const close = () => useVHostMoveStore.getState().setRefused(null);
  const secrets = (refused?.secrets ?? []).filter((s) => s.action === 'missing');
  // Without the secrets list, every problem is said in its own words.
  const others = (refused?.problems ?? []).filter((p) => secrets.length === 0 || p.kind !== 'missing_secret');

  return (
    <Modal opened={refused !== null} onClose={close} centered size="md"
      title={<Text fw={700}>Couldn't move the flow to {refused?.to}</Text>}>
      <Stack gap="sm">
        <Text size="sm" c="dimmed">
          Nothing was changed.{secrets.length > 0 && ` These secrets have no value in ${refused?.from} or ${refused?.to}:`}
        </Text>
        {secrets.map((s) => (
          <Stack key={s.name} gap={0} px="sm" py={6} style={{ border: '1px solid var(--mantine-color-default-border)', borderRadius: 'var(--mantine-radius-md)' }}>
            <Text size="sm" fw={600} ff="monospace">{s.name}</Text>
            {s.read_by?.length ? <Text size="xs" c="dimmed">Read by {s.read_by.join(', ')}</Text> : null}
          </Stack>
        ))}
        {others.map((p, i) => <Text key={i} size="sm">{p.message}</Text>)}
        <Group justify="space-between" mt="xs">
          <Anchor href="/developer?tab=secrets" size="sm" fw={600}>Open {refused?.to}'s secrets</Anchor>
          <Button size="xs" onClick={close}>Close</Button>
        </Group>
      </Stack>
    </Modal>
  );
}
