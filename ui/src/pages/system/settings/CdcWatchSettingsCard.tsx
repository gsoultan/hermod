import { useState } from 'react';
import { Button, Group, NumberInput, Paper, SimpleGrid, Stack, Switch, Text, Title } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { IconDatabaseExclamation } from '@tabler/icons-react';
import { getCdcWatchSettings, saveCdcWatchSettings, type CdcWatchSettings } from '@/lib/cdcWatch';

const defaults: CdcWatchSettings = { off: false, stale_minutes: 60, warn_gb: 10, interval_minutes: 5 };

const whole = (v: string | number, fallback: number) => {
  const n = typeof v === 'number' ? v : parseInt(v, 10);
  return Number.isFinite(n) && n >= 0 ? Math.round(n) : fallback;
};

/**
 * When Hermod warns about change logs nobody reads on source databases.
 * The warnings go to the channels above.
 */
export function CdcWatchSettingsCard() {
  const { data, isPending } = useQuery({ queryKey: ['cdc-watch', 'settings'], queryFn: getCdcWatchSettings });
  // The form starts from what is saved; until that arrives it is not shown,
  // so an early edit cannot be overwritten when it lands.
  if (isPending) return null;
  return <SettingsForm initial={data ?? defaults} />;
}

function SettingsForm({ initial }: { initial: CdcWatchSettings }) {
  const queryClient = useQueryClient();
  const [s, setS] = useState<CdcWatchSettings>(initial);

  const save = useMutation({
    mutationFn: saveCdcWatchSettings,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['cdc-watch', 'settings'] });
      notifications.show({ title: 'Saved', message: 'Change capture warnings saved.', color: 'green' });
    },
    onError: (err: Error) => notifications.show({ title: 'Not saved', message: err.message, color: 'red' }),
  });

  return (
    <Paper withBorder p="md" radius="md">
      <Group gap="xs" mb={4}>
        <IconDatabaseExclamation size="1.2rem" color="orange" />
        <Title order={4}>Change capture warnings</Title>
      </Group>
      <Text size="sm" c="dimmed" mb="md">
        Replication slots, capture jobs and binlog readers on your source databases, Hermod's and other programs', and flows about to lose their place in a change log that is not kept for them.
        One message per problem, again only if it gets worse, and one when it is cleared.
      </Text>
      <Stack gap="md">
        <Switch
          label="Warn about change logs nobody reads"
          checked={!s.off}
          onChange={(e) => setS({ ...s, off: !e.currentTarget.checked })}
        />
        <SimpleGrid cols={{ base: 1, sm: 3 }}>
          <NumberInput
            label="A reader counts as stopped after (minutes)"
            min={1}
            value={s.stale_minutes}
            onChange={(v) => setS({ ...s, stale_minutes: whole(v, s.stale_minutes) })}
            disabled={s.off}
          />
          <NumberInput
            label="Warn when one reader holds more than (GB)"
            description="Turns red at 80% of the server's own limit."
            min={1}
            value={s.warn_gb}
            onChange={(v) => setS({ ...s, warn_gb: whole(v, s.warn_gb) })}
            disabled={s.off}
          />
          <NumberInput
            label="Check every (minutes)"
            min={1}
            max={1440}
            value={s.interval_minutes}
            onChange={(v) => setS({ ...s, interval_minutes: whole(v, s.interval_minutes) })}
            disabled={s.off}
          />
        </SimpleGrid>
        <Group justify="flex-end">
          <Button size="sm" onClick={() => save.mutate(s)} loading={save.isPending} aria-label="Save change capture warnings">
            Save
          </Button>
        </Group>
      </Stack>
    </Paper>
  );
}
