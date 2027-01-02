import { useQuery } from '@tanstack/react-query'
import { Accordion, Alert, Badge, Box, Button, Code, CopyButton, Group, Loader, Paper, Progress, SimpleGrid, Stack, Text, ThemeIcon, Title } from '@mantine/core'
import { IconAlertTriangle, IconCheck, IconCopy, IconRefresh } from '@tabler/icons-react'
import { humanDuration } from '@/utils/duration'
import { bytesText, cdcWatchList, checkSourceCdc, entryFor, type CdcBlocker, type CdcEngine, type CdcEntry, type CdcHolder, type CdcKind, type CdcState, type CdcStatus } from '@/lib/cdcWatch'

const statusLook: Record<CdcStatus, { color: string; icon: React.ReactNode; label: string }> = {
  ok: { color: 'green', icon: <IconCheck size="1rem" />, label: 'Fine' },
  warn: { color: 'orange', icon: <IconAlertTriangle size="1rem" />, label: 'Worth a look' },
  err: { color: 'red', icon: <IconAlertTriangle size="1rem" />, label: 'Problem' },
}

const kindWords: Record<CdcKind, string> = {
  logical_slot: 'Replication slot',
  physical_slot: 'Physical slot',
  capture_job: 'SQL Server Agent job',
  capture_instance: 'Capture instance',
  binlog_reader: 'Binlog reader',
  binlog_retention: 'Binlog retention',
  archive_area: 'Archived redo',
  oplog: 'Oplog',
  redo_logs: 'Redo logs',
  flow_place: 'Where a flow reads on',
}

const stateWords: Record<CdcState, string> = {
  reading: 'Keeping up',
  idle: 'Idle',
  unread: 'Nobody reads it',
  behind: 'Behind',
  at_risk: 'About to lose its place',
  lost: 'Lost',
  stopped: 'Stopped',
  other: 'Other reader',
  filling: 'Filling up',
  full: 'Cannot be written',
  off: 'Off',
}

const ledes: Record<CdcEngine, string> = {
  postgres: 'Everything that makes PostgreSQL keep its change log (WAL) for a reader, including programs that are not Hermod. A reader that stops leaves the log growing until the disk is full.',
  sqlserver: "SQL Server's capture job and the capture instances it fills. While the job is stopped, the transaction log cannot be reused and keeps growing.",
  mysql: 'Who reads the binary log, and how long MySQL keeps it. MySQL deletes binlog by age, not per reader, so a stopped reader does not fill the disk; how long binlog is kept does. A flow stopped for longer than that loses its place.',
  mongodb: 'How far back the oplog reaches, and where each flow goes on reading in it. MongoDB drops the oldest changes to make room, whether or not they were read, so a flow stopped for too long loses its place.',
  oracle: 'Where Oracle keeps the redo LogMiner reads, how far back it reaches, and where each flow goes on reading in it. When that place is full, every change on the database waits. A backup job usually deletes archived redo whether or not it was read, so a flow stopped for too long loses its place.',
}

const heldWords: Partial<Record<CdcEngine, string>> = {
  postgres: 'WAL held',
  sqlserver: 'change tables and log held',
  mysql: 'binlog on disk',
  mongodb: 'oplog on disk',
}

function stateWord(h: CdcHolder): string {
  return h.state === 'behind' && h.blocked_by ? 'Held by a transaction' : stateWords[h.state]
}

const wrap = { overflowWrap: 'anywhere' } as const

function who(h: CdcHolder): string {
  // Oracle archives redo for recovery; LogMiner flows only read it.
  if (h.kind === 'archive_area') {
    const readers = [...new Set((h.owners ?? []).map((o) => o.workflow_name).filter(Boolean))]
    return readers.length ? `Read by ${readers.join(', ')}` : 'No flow reads it yet'
  }
  if (!h.hermod) return h.client ? `Not Hermod · ${h.client}` : 'Not Hermod'
  if (h.orphan) return 'Hermod · left behind'
  const flows = (h.owners ?? []).map((o) => o.workflow_name).filter(Boolean)
  return flows.length ? `Hermod · ${flows.join(', ')}` : 'Hermod'
}

function Held({ h }: { h: CdcHolder }) {
  if (h.held_bytes <= 0) return null
  const pct = h.limit_bytes > 0 ? Math.min(100, (h.held_bytes / h.limit_bytes) * 100) : 0
  return (
    <Box w={{ base: '100%', sm: 180 }} style={{ flex: 'none' }}>
      <Text size="sm"><b>{bytesText(h.held_bytes)}</b> {h.kind === 'archive_area' ? 'used' : 'held'}</Text>
      {h.limit_bytes > 0 && (
        <>
          <Progress value={Math.max(pct, 2)} color={statusLook[h.status].color} size="sm" my={4} aria-label={`${Math.round(pct)}% of the limit`} />
          <Text size="xs" c="dimmed">of {bytesText(h.limit_bytes)}{h.kind === 'archive_area' ? '' : ' before it is dropped'}</Text>
        </>
      )}
    </Box>
  )
}

function HolderHead({ h }: { h: CdcHolder }) {
  const look = statusLook[h.status]
  return (
    <Group wrap="nowrap" align="flex-start" gap="sm">
      <ThemeIcon variant="transparent" color={look.color} size="sm" aria-label={look.label} mt={2}>{look.icon}</ThemeIcon>
      <Group justify="space-between" align="flex-start" gap="sm" style={{ flex: 1, minWidth: 0 }}>
        <Box style={{ minWidth: 0, flex: 1 }}>
          <Group gap={8} wrap="wrap">
            <Text fw={600} style={wrap}>{h.name}</Text>
            <Badge size="sm" variant="light" color={h.status === 'ok' ? 'green' : look.color}>{stateWord(h)}</Badge>
          </Group>
          <Text size="sm" c="dimmed" style={wrap}>{kindWords[h.kind]} · {who(h)}</Text>
        </Box>
        <Held h={h} />
      </Group>
    </Group>
  )
}

function Facts({ facts }: { facts: { label: string; value: string }[] }) {
  return (
    <SimpleGrid cols={{ base: 2, sm: 4 }} spacing="sm">
      {facts.map((f) => (
        <Box key={f.label}>
          <Text size="xs" c="dimmed">{f.label}</Text>
          <Text size="sm" fw={500} style={wrap}>{f.value}</Text>
        </Box>
      ))}
    </SimpleGrid>
  )
}

function blockerFacts(b: CdcBlocker) {
  return [
    { label: 'Transaction', value: b.kind === 'prepared' ? `Prepared as ${b.gid}` : `Session ${b.pid}` },
    { label: 'Open for', value: b.open_seconds < 0 ? 'Hidden from Hermod' : humanDuration(b.open_seconds * 1000) },
    { label: 'Program', value: b.app },
    { label: 'User', value: b.user },
    { label: 'In database', value: b.database },
    { label: 'Doing', value: b.state },
  ].filter((f): f is { label: string; value: string } => Boolean(f.value))
}

function HolderBody({ h }: { h: CdcHolder }) {
  return (
    <Stack gap="sm" pl={{ base: 0, sm: 34 }}>
      <Text size="sm" style={wrap}>{h.reason}</Text>
      {h.blocked_by && (
        <Paper withBorder radius="md" p="sm" role="group" aria-label="The transaction holding it">
          <Facts facts={blockerFacts(h.blocked_by)} />
        </Paper>
      )}
      {h.facts?.length ? <Facts facts={h.facts} /> : null}
      {h.fix && (
        <Box>
          <Text size="xs" fw={600} c="dimmed" tt="uppercase" style={{ letterSpacing: '.06em' }} mb={6}>{h.kind === 'flow_place' ? 'To keep the change log longer' : 'To fix it, run this on the database'}</Text>
          <Group wrap="nowrap" align="flex-start" gap="xs">
            <Code block style={{ flex: 1, minWidth: 0, whiteSpace: 'pre-wrap', ...wrap }}>{h.fix}</Code>
            <CopyButton value={h.fix}>
              {({ copied, copy }) => (
                <Button size="xs" variant="default" onClick={copy} leftSection={copied ? <IconCheck size="0.9rem" /> : <IconCopy size="0.9rem" />}>
                  {copied ? 'Copied' : 'Copy'}
                </Button>
              )}
            </CopyButton>
          </Group>
        </Box>
      )}
      {h.caution && (
        <Alert color="orange" variant="light" icon={<IconAlertTriangle size="1rem" />} p="xs">
          <Text size="sm" style={wrap}>{h.caution}</Text>
        </Alert>
      )}
    </Stack>
  )
}

function Summary({ entry }: { entry: CdcEntry }) {
  const r = entry.report!
  const tile = (n: React.ReactNode, label: string, color?: string) => (
    <Paper key={label} withBorder radius="md" px="md" py="xs">
      <Text fw={700} size="lg" c={color}>{n}</Text>
      <Text size="sm" c="dimmed">{label}</Text>
    </Paper>
  )
  const held = heldWords[entry.engine]
  // MongoDB and Oracle keep nothing for a reader, so nothing there can be
  // unread; and Oracle's one size is on its row.
  const tiles = [
    entry.engine !== 'mongodb' && entry.engine !== 'oracle' && tile(r.unread, 'nobody reads', r.unread > 0 ? 'red' : undefined),
    tile(r.behind, 'behind', r.behind > 0 ? 'orange' : undefined),
    held && tile(bytesText(r.held_bytes), held),
  ].filter(Boolean)
  return (
    <SimpleGrid cols={{ base: tiles.length }} spacing="sm" aria-label="Summary">
      {tiles}
    </SimpleGrid>
  )
}

function Report({ entry }: { entry: CdcEntry }) {
  const r = entry.report!
  const firstProblem = r.holders.find((h) => h.status !== 'ok')
  return (
    <Stack gap="md">
      <Summary entry={entry} />
      {r.limited && <Alert color="gray" title="Some of it was hidden from Hermod">{r.limited}</Alert>}
      {r.holders.length === 0 ? (
        // An Oracle report with nothing in it is one Hermod was not allowed
        // to read, which the notice above says.
        entry.engine !== 'oracle' && <Text size="sm" c="dimmed">Nothing on this database keeps change log for a reader.</Text>
      ) : (
        <Accordion variant="separated" radius="md" multiple defaultValue={firstProblem ? [firstProblem.name] : []} chevronPosition="right">
          {r.holders.map((h) => (
            <Accordion.Item key={`${h.kind}:${h.name}`} value={h.name} data-holder={h.name} data-status={h.status}>
              <Accordion.Control>
                <HolderHead h={h} />
              </Accordion.Control>
              <Accordion.Panel><HolderBody h={h} /></Accordion.Panel>
            </Accordion.Item>
          ))}
        </Accordion>
      )}
      {r.notes?.length ? <Text size="sm" c="dimmed">Also checked: {r.notes.join(' · ')}.</Text> : null}
    </Stack>
  )
}

interface ChangeCaptureProps {
  sourceId: string
  /** Checking connects to the database, so it takes an editor. */
  canCheck: boolean
}

/**
 * What keeps change log on a source's database, Hermod's and other
 * programs': replication slots, SQL Server capture jobs, binlog readers; and, on
 * MySQL, MongoDB and Oracle, whether a flow is about to lose its place. An
 * editor checks now; anyone else sees the background watch's last check.
 * It only reads, and the fixes are commands for a person to run.
 */
export function ChangeCapture({ sourceId, canCheck }: ChangeCaptureProps) {
  const now = useQuery({
    queryKey: ['sources', sourceId, 'cdc-check'],
    queryFn: () => checkSourceCdc(sourceId),
    enabled: canCheck,
    staleTime: 0,
    retry: false,
  })
  const watched = useQuery({
    queryKey: ['cdc-watch'],
    queryFn: cdcWatchList,
    enabled: !canCheck,
  })
  const q = canCheck ? now : watched
  const entry = canCheck ? now.data : entryFor(watched.data, sourceId)

  let body: React.ReactNode
  if (q.isPending) {
    body = <Group gap="sm"><Loader size="sm" /><Text c="dimmed">Reading what keeps change log on this database…</Text></Group>
  } else if (q.isError) {
    body = (
      <Alert color="red" icon={<IconAlertTriangle size="1rem" />} title="Hermod could not check change capture here">
        <Stack gap="xs" align="flex-start">
          <Text size="sm" style={wrap}>{(q.error as Error).message}</Text>
          <Button size="xs" variant="light" leftSection={<IconRefresh size="0.9rem" />} onClick={() => q.refetch()}>Try again</Button>
        </Stack>
      </Alert>
    )
  } else if (!entry?.report) {
    body = <Text size="sm" c="dimmed">{entry?.error ? `The last background check failed: ${entry.error}` : 'Not checked yet. Hermod checks every few minutes in the background.'}</Text>
  } else {
    body = <Report entry={entry} />
  }

  return (
    <Stack gap="sm">
      <Group justify="space-between" align="flex-start" gap="sm">
        <Box style={{ flex: 1, minWidth: 0 }}>
          <Title order={4}>Change capture on this database</Title>
          <Text size="sm" c="dimmed" maw={720}>{ledes[entry?.engine ?? 'postgres']}</Text>
        </Box>
        {canCheck && (
          <Button size="xs" variant="default" leftSection={<IconRefresh size="0.9rem" />} loading={now.isFetching} onClick={() => now.refetch()}>Check again</Button>
        )}
      </Group>
      {entry?.report && (
        <Text size="sm" c="dimmed">Checked {new Date(entry.checked_at).toLocaleTimeString()}, and every few minutes in the background. Hermod only reads; nothing on the database is changed.</Text>
      )}
      {body}
    </Stack>
  )
}
