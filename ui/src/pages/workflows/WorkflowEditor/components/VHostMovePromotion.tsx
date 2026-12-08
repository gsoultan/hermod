import { useState } from 'react';
import { Badge, Box, Button, Group, Paper, Stack, Text } from '@mantine/core';
import { useQueryClient } from '@tanstack/react-query';
import { getSessionRole } from '@/auth/session';
import { environmentKeys, linkForVHost, useLinks, useSent, viaForNewVHost, type Link } from '@/lib/environments';
import { AddVHostsDialog } from '@/pages/environments/AddVHostsDialog';

interface Props {
  workflowId: string;
  /** The vhost the flow is saved in. */
  savedVHost: string;
  /** The vhost chosen in the editor, not saved yet. */
  vhost: string;
}

const there = (l: Link) => `${l.name} › ${l.target_vhost || 'every vhost'}`;

/**
 * Where the flow promotes after the move. A route belongs to a vhost, not to
 * a flow, so a move to a vhost with none leaves the flow with nowhere to be
 * promoted, and a copy already promoted stays in the old vhost over there,
 * which refuses a send from another one. Said here, before the save; the
 * save itself is not held up by it.
 */
export function VHostMovePromotion({ workflowId, savedVHost, vhost }: Props) {
  const admin = getSessionRole() === 'Administrator';
  const queryClient = useQueryClient();
  const { data: links } = useLinks();
  const { data: sent } = useSent();
  const [connecting, setConnecting] = useState(false);
  const all = links ?? [];
  const from = linkForVHost(all, savedVHost);
  const to = linkForVHost(all, vhost);
  if (!from && !to) return null;

  // Sent through the old route and live there: production keeps that copy in the old vhost.
  const landed = from && (sent ?? []).some((p) => p.peer_id === from.id && p.workflow_id === workflowId && p.status === 'deployed');
  const stranded = landed && from.id !== to?.id && !!from.target_vhost && from.target_vhost !== to?.target_vhost;
  const route = viaForNewVHost(all);

  return (
    <Paper withBorder radius="md" style={{ overflow: 'hidden' }} data-testid="vhost-move-promotion">
      <Box px="md" py="sm" bg="var(--mantine-color-default-hover)">
        <Group justify="space-between" wrap="nowrap" gap="xs">
          <Text fw={700} size="sm">Promotion</Text>
          {to
            ? <Badge size="sm" variant="light" color="green" style={{ flex: 'none' }}>Promotes</Badge>
            : <Badge size="sm" variant="light" color="orange" style={{ flex: 'none' }}>Stops here</Badge>}
        </Group>
      </Box>
      <Stack gap="xs" px="md" py="sm">
        <Text size="sm" c="dimmed">
          {to
            ? `${vhost} promotes to ${there(to)}.`
            : `${from ? `${savedVHost} promotes to ${there(from)}. ` : ''}${vhost} doesn't promote anywhere yet, so after the move Promote has nowhere to send this flow.`}
        </Text>
        {stranded && from && (
          <Text size="sm" c="dimmed">
            <b>Already on {from.name}, in {from.target_vhost}.</b> {from.name} keeps its copy there and will refuse a send
            from {vhost} until that copy is in {to?.target_vhost || vhost} on {from.name} too.
          </Text>
        )}
        {!to && (admin && route ? (
          <Group>
            <Button size="xs" onClick={() => setConnecting(true)}>Connect {vhost} to {route.server}</Button>
          </Group>
        ) : !admin && (
          <Text size="sm" c="dimmed">An administrator connects it. After you save, Promote lets you ask an administrator.</Text>
        ))}
      </Stack>
      {route && (
        <AddVHostsDialog
          opened={connecting}
          via={route.via}
          taken={all.map((l) => l.vhost).filter(Boolean)}
          preselect={vhost}
          onClose={() => { setConnecting(false); void queryClient.invalidateQueries({ queryKey: environmentKeys.links }); }}
        />
      )}
    </Paper>
  );
}
