import { Alert, Anchor, Badge, Box, Button, Group, Loader, Paper, Stack, Text, ThemeIcon } from '@mantine/core';
import { useDebouncedValue } from '@mantine/hooks';
import { useQuery } from '@tanstack/react-query';
import { IconAlertCircle, IconCloudUpload, IconDatabase, IconRoute, IconSquarePlus } from '@tabler/icons-react';
import { useEffect } from 'react';
import { actionColor, actionLabel, planReason, planVHostMove, type MovePlan } from '@/lib/vhostMove';
import { VHostMoveSecrets } from './VHostMoveSecrets';
import { VHostMovePromotion } from './VHostMovePromotion';
import { useVHostMoveStore } from '../store/useVHostMoveStore';

interface Props {
  workflowId: string;
  /** The vhost the flow is saved in. */
  savedVHost: string;
  /** The vhost chosen in the editor, not saved yet. */
  vhost: string;
  /** The editor's steps, as the save would send them. */
  nodes: { id: string; type: string; ref_id?: string; config?: any; label?: string }[];
  onKeep: () => void;
}

/**
 * Shown under "Virtual host" once it differs from the saved one: what the save
 * will do to each connection the flow uses from the vhost it leaves, and
 * anything that refuses the save, before it is pressed.
 */
export function VHostMovePlan({ workflowId, savedVHost, vhost, nodes, onKeep }: Props) {
  // Only what decides the plan: which connections the steps name.
  const sent = nodes.map((n) => ({ id: n.id, type: n.type, ref_id: n.ref_id, config: n.config }));
  const [debounced] = useDebouncedValue(JSON.stringify(sent), 300);
  const { data: plan, isLoading, isError } = useQuery<MovePlan>({
    queryKey: ['vhost-move', workflowId, vhost, debounced],
    queryFn: ({ signal }) => planVHostMove(workflowId, vhost, JSON.parse(debounced), signal),
    staleTime: 10_000,
    retry: false,
  });

  // Ticks to keep an old copy belong to one destination.
  useEffect(() => { useVHostMoveStore.getState().reset(); }, [vhost]);

  const label = (id: string) => nodes.find((n) => n.id === id)?.label || id;
  // The server names a step by its id ("step n3 reads ..."); show its label.
  const worded = (message: string) => message.replace(/^step (\S+)/, (whole, id: string) =>
    nodes.some((n) => n.id === id) ? label(id) : whole);
  const steps = nodes.filter((n) => n.type !== 'source' && n.type !== 'sink');
  const items = plan?.items ?? [];
  // A missing secret is fixed in its row in the secrets list.
  const problems = (plan?.problems ?? []).filter((p) => p.kind !== 'missing_secret' || !plan?.secrets?.length);
  const subflows = plan?.subflows ?? [];
  const viaStep = items.filter((it) => (it.node_ids ?? []).some((id) => steps.some((s) => s.id === id)));

  return (
    <Stack gap="sm" data-testid="vhost-move-plan">
      <Paper withBorder radius="md" style={{ overflow: 'hidden' }}>
        <Box px="md" py="sm" bg="var(--mantine-color-default-hover)">
          <Text fw={700} size="sm">When you save, its connections follow</Text>
          <Text size="xs" c="dimmed">
            {isLoading ? 'Working out what moves…'
              : items.length === 0 ? `None of its connections are in ${savedVHost}.`
              : `${items.length} ${items.length === 1 ? 'connection is' : 'connections are'} in ${savedVHost}.`}
          </Text>
        </Box>
        {isLoading && <Group p="md"><Loader size="sm" /></Group>}
        {isError && <Text size="sm" c="red" p="md">Could not work out the move. Saving will still check it.</Text>}
        {items.map((it) => (
          <Group key={`${it.kind}:${it.id}`} wrap="nowrap" align="flex-start" gap="sm" px="md" py="sm" style={{ borderTop: '1px solid var(--mantine-color-default-border)' }}>
            <ThemeIcon variant="light" color="gray" size={28} radius="md">
              {it.kind === 'source' ? <IconDatabase size="1rem" /> : <IconCloudUpload size="1rem" />}
            </ThemeIcon>
            <Box style={{ flex: 1, minWidth: 0 }}>
              <Group justify="space-between" wrap="nowrap" gap="xs">
                <Text size="sm" fw={600} truncate>{it.name}</Text>
                <Badge size="sm" variant="light" color={actionColor(it.action)} style={{ flex: 'none' }}>{actionLabel(it, plan!.to)}</Badge>
              </Group>
              <Text size="xs" c="dimmed">{planReason(it, plan!)}</Text>
            </Box>
          </Group>
        ))}
      </Paper>

      {plan && (steps.length > 0 || subflows.length > 0) && (
        <Paper withBorder radius="md" style={{ overflow: 'hidden' }}>
          <Box px="md" py="sm" bg="var(--mantine-color-default-hover)">
            <Text fw={700} size="sm">Its steps</Text>
            <Text size="xs" c="dimmed">
              The {steps.length} {steps.length === 1 ? 'step moves' : 'steps move'} with the flow. What they point at follows the same rules.
            </Text>
          </Box>
          {viaStep.map((it) => (it.node_ids ?? []).filter((id) => steps.some((s) => s.id === id)).map((id) => (
            <Group key={`${id}:${it.id}`} wrap="nowrap" align="flex-start" gap="sm" px="md" py="sm" style={{ borderTop: '1px solid var(--mantine-color-default-border)' }}>
              <ThemeIcon variant="light" color="gray" size={28} radius="md"><IconSquarePlus size="1rem" /></ThemeIcon>
              <Box style={{ flex: 1, minWidth: 0 }}>
                <Text size="sm" fw={600} truncate>{label(id)}</Text>
                <Text size="xs" c="dimmed">Its database {it.name}: {actionLabel(it, plan.to).toLowerCase()}, as above.</Text>
              </Box>
            </Group>
          )))}
          {subflows.map((sf) => (
            <Group key={sf.node_id} wrap="nowrap" align="flex-start" gap="sm" px="md" py="sm" style={{ borderTop: '1px solid var(--mantine-color-default-border)' }}>
              <ThemeIcon variant="light" color="gray" size={28} radius="md"><IconRoute size="1rem" /></ThemeIcon>
              <Box style={{ flex: 1, minWidth: 0 }}>
                <Group justify="space-between" wrap="nowrap" gap="xs">
                  <Text size="sm" fw={600} truncate>{label(sf.node_id)}</Text>
                  {sf.vhost && sf.vhost !== plan.to && <Badge size="sm" variant="light" color="orange" style={{ flex: 'none' }}>Sub-flow stays</Badge>}
                </Group>
                <Text size="xs" c="dimmed">
                  {sf.vhost && sf.vhost !== plan.to
                    ? `Calls ${sf.name || 'a sub-flow'} in ${sf.vhost}, which is not copied. It keeps working from there.`
                    : `Calls ${sf.name || 'a sub-flow'}.`}
                </Text>
              </Box>
            </Group>
          ))}
        </Paper>
      )}

      {plan && <VHostMoveSecrets plan={plan} workflowId={workflowId} />}

      <VHostMovePromotion workflowId={workflowId} savedVHost={savedVHost} vhost={vhost} />

      {problems.map((p, i) => (
        <Alert key={i} color="red" variant="light" icon={<IconAlertCircle size="1rem" />}
          title={p.kind === 'step_secret' ? `${plan!.to} is missing a secret a step reads` : `${plan!.to} is missing a secret ${p.subject ?? 'a connection'} reads`}>
          <Text size="sm">{worded(p.message)}</Text>
          <Anchor href="/developer?tab=secrets" size="sm" fw={600}>Open {plan!.to}'s secrets</Anchor>
        </Alert>
      ))}

      <Group justify="flex-end">
        <Button variant="subtle" size="xs" onClick={onKeep}>Keep it in {savedVHost}</Button>
      </Group>
    </Stack>
  );
}
