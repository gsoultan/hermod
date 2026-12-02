import { Alert, Button, Group, Stack, Text } from '@mantine/core'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { notifications } from '@mantine/notifications'
import { approveRename, declineRename, environmentKeys, useRenames, waitingRenames } from '@/lib/environments'

/**
 * Renames a linked instance asked of vhosts here and that wait for an
 * administrator, because the vhost's approval rule asks for one. Approving
 * renames the vhost with everything in it; running workflows restart once
 * under the new name.
 */
export function RenameRequests() {
  const queryClient = useQueryClient()
  const { data } = useRenames()
  const refresh = () => Promise.all([
    queryClient.invalidateQueries({ queryKey: environmentKeys.renames }),
    queryClient.invalidateQueries({ queryKey: environmentKeys.peers }),
    queryClient.invalidateQueries({ queryKey: ['vhosts'] }),
  ])
  const onError = (err: Error) => notifications.show({ color: 'red', title: 'Not renamed', message: err.message })
  const approve = useMutation({ mutationFn: approveRename, onSuccess: refresh, onError })
  const decline = useMutation({ mutationFn: declineRename, onSuccess: refresh, onError })
  const waiting = waitingRenames(data)
  if (waiting.length === 0) return null
  return (
    <Stack gap="xs">
      {waiting.map((r) => (
        <Alert key={r.id} color="yellow" variant="light" title={`Rename ${r.from} to ${r.to}?`}>
          <Group justify="space-between" wrap="wrap" align="flex-end">
            <Text size="sm">
              {r.from_env || 'A linked instance'} renamed its vhost{r.sender ? ` (${r.sender})` : ''} and asks this one to
              follow. Its workflows, connections and history move with it, and running workflows restart once under the
              new name. Declining keeps the name here; releases still land.
            </Text>
            <Group gap="xs">
              <Button size="xs" variant="default" aria-label={`Decline renaming ${r.from}`}
                loading={decline.isPending && decline.variables === r.id} onClick={() => decline.mutate(r.id)}>Decline</Button>
              <Button size="xs" aria-label={`Rename ${r.from} to ${r.to}`}
                loading={approve.isPending && approve.variables === r.id} onClick={() => approve.mutate(r.id)}>Rename</Button>
            </Group>
          </Group>
        </Alert>
      ))}
    </Stack>
  )
}
