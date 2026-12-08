import { useState } from 'react';
import { Badge, Box, Button, Checkbox, Group, Paper, PasswordInput, Stack, Text } from '@mantine/core';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useShallow } from 'zustand/react/shallow';
import { describeError } from '@/lib/queryClient';
import { saveVHostSecret, vhostSecretsKey } from '@/lib/vhostSecrets';
import {
  secretColor, secretCounts, secretLabel, secretReason, sortedSecrets,
  type MovePlan, type MoveSecret,
} from '@/lib/vhostMove';
import { useVHostMoveStore } from '../store/useVHostMoveStore';

const rowStyle = { borderTop: '1px solid var(--mantine-color-default-border)' };

/**
 * The secrets the moving parts read, and what the save does to each: copied,
 * moved, left as the new vhost has it, or waiting for a value typed here.
 */
export function VHostMoveSecrets({ plan, workflowId }: { plan: MovePlan; workflowId: string }) {
  const all = sortedSecrets(plan.secrets);
  const listed = all.filter((s) => s.action !== 'global');
  const globals = all.length - listed.length;
  if (all.length === 0) return null;

  return (
    <Paper withBorder radius="md" style={{ overflow: 'hidden' }} data-testid="vhost-move-secrets">
      <Box px="md" py="sm" bg="var(--mantine-color-default-hover)">
        <Group justify="space-between" gap="xs">
          <Text fw={700} size="sm">Secrets</Text>
          <Text size="xs" c="dimmed">{listed.length} read by what moves</Text>
        </Group>
        <Group gap={6} mt={6}>
          {secretCounts(listed).map((c) => <Badge key={c} size="sm" variant="default" tt="none">{c}</Badge>)}
        </Group>
      </Box>
      {listed.map((s) => <SecretRow key={s.name} secret={s} plan={plan} workflowId={workflowId} />)}
      {globals > 0 && (
        <Text size="xs" c="dimmed" px="md" py="sm" style={rowStyle}>
          {globals} global {globals === 1 ? 'secret works' : 'secrets work'} everywhere and {globals === 1 ? "isn't" : "aren't"} listed.
        </Text>
      )}
    </Paper>
  );
}

function SecretRow({ secret: s, plan, workflowId }: { secret: MoveSecret; plan: MovePlan; workflowId: string }) {
  const { keep, toggleKeep } = useVHostMoveStore(useShallow((st) => ({ keep: st.keep, toggleKeep: st.toggleKeep })));
  return (
    <Stack gap={4} px="md" py="sm" style={rowStyle} data-testid="secret-row">
      <Group justify="space-between" wrap="nowrap" gap="xs">
        <Text size="sm" fw={600} ff="monospace" truncate data-testid="secret-name">{s.name}</Text>
        <Badge size="sm" variant="light" color={secretColor(s)} style={{ flex: 'none' }}>{secretLabel(s, plan.to)}</Badge>
      </Group>
      <Text size="xs" c="dimmed">{secretReason(s, plan)}</Text>
      {s.read_by?.length ? <Text size="xs" c="dimmed">Read by {s.read_by.join(', ')}</Text> : null}
      {s.action === 'missing' && <AddValue name={s.name} to={plan.to} workflowId={workflowId} />}
      {s.remove_old && (
        <Checkbox size="xs" mt={2} label={`Keep a copy in ${plan.from}`}
          checked={keep.includes(s.name)} onChange={() => toggleKeep(s.name)} />
      )}
    </Stack>
  );
}

/** The value for a secret neither vhost has, saved straight into the new one. */
function AddValue({ name, to, workflowId }: { name: string; to: string; workflowId: string }) {
  const [value, setValue] = useState('');
  const qc = useQueryClient();
  const add = useMutation({
    mutationFn: () => saveVHostSecret(to, name, value),
    onSuccess: () => {
      setValue('');
      qc.invalidateQueries({ queryKey: ['vhost-move', workflowId] });
      qc.invalidateQueries({ queryKey: vhostSecretsKey(to) });
    },
    // Shown in the row, where it was typed.
    onError: () => {},
  });
  return (
    <Group gap="xs" wrap="nowrap" align="flex-end" mt={2}>
      <PasswordInput size="xs" style={{ flex: 1 }} label={`Value for ${to}`} value={value}
        onChange={(e) => setValue(e.currentTarget.value)} autoComplete="new-password"
        error={add.isError ? describeError(add.error) : undefined} />
      <Button size="xs" disabled={value === ''} loading={add.isPending} onClick={() => add.mutate()}>Add</Button>
    </Group>
  );
}
