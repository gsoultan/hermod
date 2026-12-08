import { useState } from 'react'
import { Alert, Button, Group, Text } from '@mantine/core'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { formatDateTime } from '@/utils/dateUtils'
import {
  dismissConnectRequest, environmentKeys, useConnectRequests, useLinks, viaForNewVHost, type ConnectRequest,
} from '@/lib/environments'
import { AddVHostsDialog } from './AddVHostsDialog'

/**
 * Vhosts someone who may promote, but not connect, asked an administrator to
 * connect. Connecting answers the request, which then leaves the list.
 */
export function ConnectRequests() {
  const queryClient = useQueryClient()
  const { data: reqs } = useConnectRequests()
  const { data: links } = useLinks()
  const [connecting, setConnecting] = useState<ConnectRequest | null>(null)
  const route = viaForNewVHost(links ?? [])
  const refresh = () => Promise.all([
    queryClient.invalidateQueries({ queryKey: environmentKeys.connectRequests }),
    queryClient.invalidateQueries({ queryKey: environmentKeys.links }),
  ])
  const dismiss = useMutation({ mutationFn: dismissConnectRequest, onSuccess: refresh })
  if (!reqs || reqs.length === 0) return null
  return (
    <>
      {reqs.map((r) => (
        <Alert key={r.id} color="orange" variant="light" title={`${r.vhost} doesn't promote anywhere yet`}>
          <Group justify="space-between" wrap="wrap" gap="sm">
            <Text size="sm">
              {r.requested_by} asked on {formatDateTime(r.requested_at)} to connect it, to promote <b>{r.workflow_name}</b>.
              {route ? ` It adds a vhost called ${r.vhost} on ${route.server}, created there if it is missing.` : ' Connect your production server first.'}
            </Text>
            <Group gap="xs">
              <Button size="xs" variant="default" aria-label={`Dismiss ${r.vhost}`} onClick={() => dismiss.mutate(r.id)}>Dismiss</Button>
              {route && (
                <Button size="xs" aria-label={`Connect ${r.vhost}`} onClick={() => setConnecting(r)}>
                  Connect {r.vhost} to {route.server}
                </Button>
              )}
            </Group>
          </Group>
        </Alert>
      ))}
      <AddVHostsDialog
        opened={connecting !== null}
        via={route?.via ?? null}
        taken={(links ?? []).map((l) => l.vhost).filter(Boolean)}
        preselect={connecting?.vhost}
        onClose={() => { setConnecting(null); void refresh() }}
      />
    </>
  )
}
