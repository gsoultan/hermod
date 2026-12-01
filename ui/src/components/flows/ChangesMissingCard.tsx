import { useState } from 'react'
import { Alert, Button, Code, Group, Stack, Text, Title } from '@mantine/core'
import { IconAlertTriangle } from '@tabler/icons-react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  changesMissingKey,
  getChangesMissing,
  resolveChangesMissing,
  retentionFix,
  when,
  type GapChoice,
} from '@/lib/changesMissing'

interface Props {
  workflowId: string
  canEdit: boolean
}

/**
 * Shown when a flow stopped because its source's change log no longer holds
 * the changes it was due to read next. Hermod never skips them on its own:
 * a person chooses to re-read the tables or to continue without them.
 */
export function ChangesMissingCard({ workflowId, canEdit }: Props) {
  const qc = useQueryClient()
  const [confirming, setConfirming] = useState(false)
  const gap = useQuery({
    queryKey: changesMissingKey(workflowId),
    queryFn: ({ signal }) => getChangesMissing(workflowId, signal),
    refetchInterval: 30_000,
  })
  const resolve = useMutation({
    mutationFn: (choice: GapChoice) => resolveChangesMissing(workflowId, choice),
    onSuccess: () => qc.invalidateQueries({ queryKey: changesMissingKey(workflowId) }),
  })

  const g = gap.data
  if (!g) return null

  const what = g.table ? `Changes to ${g.table}` : 'Changes'
  const dated = Boolean(g.last_read_at && g.oldest_kept_at)

  return (
    <Alert mt="md" color="red" variant="light" icon={<IconAlertTriangle size="1rem" />} aria-labelledby="changes-missing-title">
      <Stack gap="xs">
        <Title order={4} id="changes-missing-title">{what} are missing, so this flow stopped</Title>
        {dated ? (
          <Text size="sm">
            Hermod last read a change made {when(g.last_read_at)}. The oldest change the source still keeps was
            made {when(g.oldest_kept_at)}. Everything between is gone: {g.cause}.
          </Text>
        ) : (
          <Text size="sm">Everything between the two positions below is gone: {g.cause}.</Text>
        )}
        <Text size="xs" c="dimmed">
          Last read <Code>{g.last_read}</Code> · oldest still kept <Code>{g.oldest_kept}</Code>
        </Text>
        <Text size="sm">{g.fix || retentionFix(g.engine)}</Text>
        {canEdit ? (
          <Group gap="xs" wrap="wrap">
            <Button size="xs" color="red" loading={resolve.isPending && resolve.variables === 'reread'}
              onClick={() => resolve.mutate('reread')}>
              Re-read and continue
            </Button>
            {confirming ? (
              <>
                <Text size="sm">The missing changes will not reach the destination.</Text>
                <Button size="xs" variant="default" loading={resolve.isPending && resolve.variables === 'continue'}
                  onClick={() => resolve.mutate('continue')}>
                  Yes, continue without them
                </Button>
                <Button size="xs" variant="subtle" onClick={() => setConfirming(false)}>Cancel</Button>
              </>
            ) : (
              <Button size="xs" variant="default" onClick={() => setConfirming(true)}>Continue with the gap</Button>
            )}
          </Group>
        ) : (
          <Text size="sm" c="dimmed">An Editor can choose to re-read the table or to continue with the gap.</Text>
        )}
        {resolve.isError && <Text size="sm" c="red">{(resolve.error as Error).message}</Text>}
      </Stack>
    </Alert>
  )
}
