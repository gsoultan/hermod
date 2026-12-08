import { useState } from 'react'
import { Alert, Anchor, Button, Group, Paper, Stack, Text } from '@mantine/core'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link as RouterLink } from '@tanstack/react-router'
import { IconAlertTriangle, IconCheck, IconKey } from '@tabler/icons-react'
import { getSessionRole } from '@/auth/session'
import { formatDateTime } from '@/utils/dateUtils'
import { environmentKeys, requestConnect, useLinks, viaForNewVHost, type Unlinked } from '@/lib/environments'
import { AddVHostsDialog } from './AddVHostsDialog'

interface UnlinkedFlowProps {
  u: Unlinked
  onLeaveOut: () => void
  /** Run the checks again: the vhost was connected, or an administrator was asked. */
  onChanged: () => void
}

/**
 * A flow in the promote dialog whose vhost promotes nowhere. It says so, and
 * offers the way out the person has: an administrator connects the vhost
 * from here, anyone else asks one. The secrets the flow reads are listed, so
 * the values the other side will need are no surprise once it is connected.
 */
export function UnlinkedFlow({ u, onLeaveOut, onChanged }: UnlinkedFlowProps) {
  const admin = getSessionRole() === 'Administrator'
  const { data: links } = useLinks()
  const route = viaForNewVHost(links ?? [])
  const where = route?.server ?? 'the next environment'
  return (
    <Stack gap="sm">
      <Alert color="orange" icon={<IconAlertTriangle size="1rem" />} title={`${u.vhost} doesn't promote anywhere yet`}>
        <Stack gap="sm">
          {admin
            ? <AdminFix u={u} route={route} taken={(links ?? []).map((l) => l.vhost).filter(Boolean)} onLeaveOut={onLeaveOut} onChanged={onChanged} />
            : <AskFix u={u} where={where} onLeaveOut={onLeaveOut} onChanged={onChanged} />}
        </Stack>
      </Alert>
      <SecretsToCome u={u} where={where} />
    </Stack>
  )
}

function LeaveOut({ u, onLeaveOut }: { u: Unlinked; onLeaveOut: () => void }) {
  return (
    <Button size="xs" variant="default" aria-label={`Leave out ${u.workflow_name}`} onClick={onLeaveOut}>
      Leave out
    </Button>
  )
}

function AdminFix({ u, route, taken, onLeaveOut, onChanged }: {
  u: Unlinked
  route: ReturnType<typeof viaForNewVHost>
  taken: string[]
  onLeaveOut: () => void
  onChanged: () => void
}) {
  const [open, setOpen] = useState(false)
  if (!route) {
    return (
      <>
        <Text size="sm">
          This instance is not connected to any server yet, so <b>{u.workflow_name}</b> has nowhere to go. Connect your
          production server first, then add {u.vhost} to it.
        </Text>
        <Group gap="xs">
          <Button size="xs" component={RouterLink} to="/environments" search={{ tab: 'setup' } as any}>Connect a server</Button>
          <LeaveOut u={u} onLeaveOut={onLeaveOut} />
        </Group>
      </>
    )
  }
  return (
    <>
      <Text size="sm">
        {u.vhost} has no route to {route.server}, so <b>{u.workflow_name}</b> has nowhere to go. Connecting it adds a
        vhost called {u.vhost} on {route.server}, which is created there if it is missing.
      </Text>
      <Group gap="xs">
        <Button size="xs" onClick={() => setOpen(true)}>Connect {u.vhost} to {route.server}</Button>
        <LeaveOut u={u} onLeaveOut={onLeaveOut} />
      </Group>
      <AddVHostsDialog
        opened={open}
        via={route.via}
        taken={taken}
        preselect={u.vhost}
        onClose={() => { setOpen(false); onChanged() }}
      />
    </>
  )
}

function AskFix({ u, where, onLeaveOut, onChanged }: { u: Unlinked; where: string; onLeaveOut: () => void; onChanged: () => void }) {
  const queryClient = useQueryClient()
  const ask = useMutation({
    mutationFn: () => requestConnect(u.workflow_id),
    onSuccess: onChanged,
    onSettled: () => queryClient.invalidateQueries({ queryKey: environmentKeys.connectRequests }),
  })
  const asked = u.asked ?? ask.data
  return (
    <>
      <Text size="sm">
        Only an administrator can connect {u.vhost} to {where}, so <b>{u.workflow_name}</b> has nowhere to go yet. Ask
        them here, and this dialog shows when it is done.
      </Text>
      <Group gap="xs">
        {asked
          ? <Button size="xs" variant="light" color="green" leftSection={<IconCheck size="0.9rem" />} disabled>Asked</Button>
          : <Button size="xs" loading={ask.isPending} onClick={() => ask.mutate()}>Ask an administrator</Button>}
        <LeaveOut u={u} onLeaveOut={onLeaveOut} />
      </Group>
      {ask.error && <Text size="sm" c="red">{(ask.error as Error).message}</Text>}
      {asked && (
        <Text size="sm">
          {asked.requested_by} asked on {formatDateTime(asked.requested_at)}. Administrators see it on their{' '}
          <Anchor component={RouterLink} to="/approvals" size="sm">Approvals</Anchor> page.
        </Text>
      )}
    </>
  )
}

function SecretsToCome({ u, where }: { u: Unlinked; where: string }) {
  const names = u.secrets ?? []
  if (names.length === 0) return null
  return (
    <Paper withBorder radius="md" p="md">
      <Group gap="xs" wrap="nowrap" align="flex-start">
        <IconKey size="1.1rem" aria-hidden style={{ flex: 'none', marginTop: 2 }} />
        <Stack gap={2}>
          <Text fw={600} size="sm">{names.length === 1 ? '1 secret goes with it' : `${names.length} secrets go with it`}</Text>
          <Text size="sm" ff="monospace">{names.join(', ')}</Text>
          <Text size="sm" c="dimmed">
            Once {u.vhost} is connected, Promote checks which of them {where} does not have yet and asks for their values here.
          </Text>
        </Stack>
      </Group>
    </Paper>
  )
}
