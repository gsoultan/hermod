import { Alert, Badge, Box, Code, Group, Image, Paper, Stack, Table, Text } from '@mantine/core'
import { IconAlertTriangle, IconHandStop, IconWorldCog } from '@tabler/icons-react'
import { formatDuration } from '@/lib/executions'
import { isPicture, pendingSubmit, robotRun, type PendingSubmit, type RobotEntry, type RobotRun } from './robotRun'

const STATUS: Record<string, { label: string; color: string }> = {
  completed: { label: 'Completed', color: 'green' },
  failed: { label: 'Failed', color: 'red' },
  rejected: { label: 'Rejected', color: 'orange' },
  awaiting_approval: { label: 'Awaiting approval', color: 'yellow' },
  preview: { label: 'Preview', color: 'blue' },
}

const KIND: Record<string, { label: string; color: string }> = {
  step: { label: 'Step', color: 'blue' },
  model: { label: 'Model', color: 'grape' },
  approval_requested: { label: 'Approval requested', color: 'yellow' },
  approval_decision: { label: 'Decision', color: 'orange' },
}

const wrap = { whiteSpace: 'pre-wrap', wordBreak: 'break-word' } as const

function Pending({ p }: { p: PendingSubmit }) {
  return (
    <Alert color="yellow" variant="light" icon={<IconHandStop size="1rem" />} title="The browser robot wants to submit" styles={{ body: { minWidth: 0 } }}>
      <Stack gap="xs" miw={0}>
        <Text size="sm" fw={600} style={wrap}>{p.action}</Text>
        {p.url && <Text size="sm" style={wrap}>On {p.title ? `${p.title}, ` : ''}<Code>{p.url}</Code></Text>}
        {p.reason && <Text size="sm" style={wrap}>The model&apos;s reason: {p.reason}</Text>}
        {!!p.then?.length && (
          <Text size="sm" style={wrap}>Approving also lets it: {p.then.join('; ')}</Text>
        )}
        {!!p.filled?.length && (
          <Table aria-label="What the robot filled in" withTableBorder fz="sm">
            <Table.Thead>
              <Table.Tr><Table.Th>Field</Table.Th><Table.Th>Filled in with</Table.Th></Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {p.filled.map((f, i) => (
                <Table.Tr key={i}><Table.Td style={wrap}>{f.field}</Table.Td><Table.Td style={wrap}>{f.value}</Table.Td></Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        )}
        {isPicture(p.picture) && (
          <Image src={p.picture} alt="The page the robot wants to submit" radius="sm" fit="contain" style={{ border: '1px solid var(--mantine-color-default-border)' }} />
        )}
        <Text size="xs" c="dimmed">
          Approving opens the page again, fills it in the same way and submits it. Rejecting sends nothing.
        </Text>
      </Stack>
    </Alert>
  )
}

function Entry({ e }: { e: RobotEntry }) {
  const k = KIND[e.kind] ?? { label: e.kind, color: 'gray' }
  return (
    <Box component="li" pl="xs" style={{ borderLeft: `2px solid var(--mantine-color-${e.error ? 'red' : k.color}-outline)` }}>
      <Group gap={6} wrap="wrap">
        <Text size="xs" c="dimmed">{e.step}</Text>
        {e.kind !== 'step' && <Badge size="xs" variant="light" color={k.color}>{k.label}</Badge>}
        {e.title && <Text size="sm" style={wrap}>{e.title}</Text>}
        {!!e.ms && <Text size="xs" c="dimmed">{formatDuration(e.ms)}</Text>}
      </Group>
      {e.text && <Text size="sm" c="dimmed" style={wrap}>{e.text}</Text>}
      {e.error && <Text size="sm" c="var(--mantine-color-error)" style={wrap}>{e.error}</Text>}
    </Box>
  )
}

function Run({ r }: { r: RobotRun }) {
  const s = STATUS[r.status] ?? { label: r.status, color: 'gray' }
  const fmt = (n?: number) => (n ?? 0).toLocaleString('en-US')
  return (
    <Paper withBorder p="sm" radius="md">
      <Stack gap="xs">
        <Group gap="xs" wrap="wrap">
          <IconWorldCog size="1rem" aria-hidden />
          <Text size="sm" fw={700}>Browser robot run</Text>
          <Badge size="sm" variant="light" color={s.color}>{s.label}</Badge>
          {!!r.turns && (
            <Text size="xs" c="dimmed">
              {r.turns} {r.turns === 1 ? 'turn' : 'turns'} · {fmt(r.usage?.input_tokens)} in / {fmt(r.usage?.output_tokens)} out tokens
            </Text>
          )}
        </Group>
        {r.error && (
          <Alert color="red" variant="light" icon={<IconAlertTriangle size="1rem" />} p="xs">{r.error}</Alert>
        )}
        <Stack gap={6} component="ol" m={0} p={0} style={{ listStyle: 'none' }} aria-label="What the robot did">
          {r.entries.map((e, i) => <Entry key={i} e={e} />)}
        </Stack>
      </Stack>
    </Paper>
  )
}

/**
 * A browser_robot run found in a message's data: what it waits to submit, if
 * anything, and what it did. Renders nothing otherwise.
 */
export function RobotRunDetails({ data }: { data: unknown }) {
  const pending = pendingSubmit(data)
  const run = robotRun(data)
  if (!pending && !run) return null
  return (
    <Stack gap="sm">
      {pending && <Pending p={pending} />}
      {run && <Run r={run} />}
    </Stack>
  )
}
