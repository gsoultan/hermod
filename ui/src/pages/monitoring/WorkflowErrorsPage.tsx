import { useMemo, useState } from 'react'
import { useNow } from '@/hooks/useNow'
import { Alert, Box, Button, Code, Group, Paper, SimpleGrid, Stack, Text, UnstyledButton } from '@mantine/core'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { notifications } from '@mantine/notifications'
import { IconAlertTriangle, IconChevronDown, IconChevronRight } from '@tabler/icons-react'
import { apiFetch } from '@/api'
import { getSessionRole } from '@/auth/session'
import { DiagnosisCard } from '@/components/diagnosis/DiagnosisCard'
import { EmptyState, FilterBar, StatePill } from '@/components/rows'
import { useVHost } from '@/context/VHostContext'
import {
  errorState, errorsSummary, needsFixing, sortErrors, useWorkflowErrors, type WorkflowError,
} from '@/lib/workflowErrors'

type Show = 'fix' | 'all'

const SHOW_OPTIONS = [
  { value: 'fix', label: 'Needs fixing' },
  { value: 'all', label: 'All in the last 7 days' },
]

const at = (iso: string) =>
  new Date(iso).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })

/** "214 messages since Jan 2, 13:04 · last at 14:33", or how a flow stopped. */
function countLine(e: WorkflowError): string {
  if (e.kind === 'stopped') return `Stopped at ${at(e.last_failed_at)}`
  const n = `${e.count.toLocaleString('en-US')} ${e.count === 1 ? 'message' : 'messages'}`
  return e.count === 1 ? `${n} at ${at(e.last_failed_at)}` : `${n} since ${at(e.first_failed_at)} · last at ${at(e.last_failed_at)}`
}

const where = (e: WorkflowError) => {
  const flow = e.workflow_name || e.workflow_id
  return e.step_name ? `${flow} › ${e.step_name}` : flow
}

const matches = (e: WorkflowError, q: string) =>
  [e.headline, e.error, e.workflow_name, e.step_name].some((s) => (s ?? '').toLowerCase().includes(q))

function Tile({ id, label, value, tone }: { id: string; label: string; value: number; tone?: 'err' }) {
  return (
    <Paper withBorder p="md" radius="md">
      <Text size="xs" c="dimmed">{label}</Text>
      <Text data-testid={`tile-${id}`} fw={700} fz={28} c={tone === 'err' && value > 0 ? 'red.7' : undefined}>
        {value.toLocaleString('en-US')}
      </Text>
    </Paper>
  )
}

function ErrorItem({ e, now, open, onToggle, canFix, onFix, fixing }: {
  e: WorkflowError; now: Date; open: boolean; onToggle: () => void; canFix: boolean; onFix: () => void; fixing: boolean
}) {
  const state = errorState(e, now)
  const panelId = `error-${e.id}`
  const Chevron = open ? IconChevronDown : IconChevronRight
  return (
    <Box component="li" style={{ borderBottom: '1px solid var(--mantine-color-default-border)' }}>
      <UnstyledButton onClick={onToggle} aria-expanded={open} aria-controls={panelId} w="100%" px="md" py="sm">
        <Group gap="md" wrap="nowrap" align="flex-start">
          <Chevron size="1rem" style={{ flex: 'none', marginTop: 4 }} aria-hidden />
          {/* One row on a wide screen; the state wraps under the text on a phone. */}
          <Group gap="xs" wrap="wrap" justify="space-between" align="flex-start" style={{ minWidth: 0, flex: 1 }}>
            <Box style={{ minWidth: 0, flex: '1 1 260px' }}>
              <Text fw={600} data-testid="error-headline" lineClamp={2}>{e.headline}</Text>
              <Text size="sm" c="dimmed" truncate="end">{where(e)}</Text>
            </Box>
            <Stack gap={2} style={{ flex: 'none' }}>
              <StatePill tone={state.tone}>{state.label}</StatePill>
              <Text size="xs" c="dimmed">{countLine(e)}</Text>
            </Stack>
          </Group>
        </Group>
      </UnstyledButton>
      {open && (
          <Stack component="section" id={panelId} aria-label={e.headline} gap="sm" px="md" pb="md" pl={{ base: 'md', sm: 48 }}>
            {e.diagnosis
              ? <DiagnosisCard diagnosis={e.diagnosis} error={e.error} editorHref={`/workflows/${e.workflow_id}/edit`} />
              : (
                <Alert color="red" variant="light" icon={<IconAlertTriangle size="1rem" />} title="The error">
                  <Code block style={{ whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>{e.error}</Code>
                </Alert>
              )}
            <Group gap="xs" wrap="wrap">
              <Button component={Link} to="/workflows/$id" params={{ id: e.workflow_id } as never} variant="default" size="xs">
                Open the flow
              </Button>
              {e.traced && e.last_message_id && (
                <Button component={Link} to="/workflows/$id" params={{ id: e.workflow_id } as never}
                  search={{ tab: 'runs', run: e.last_message_id } as never} variant="default" size="xs">
                  See a failed run
                </Button>
              )}
              {e.dead_lettered && (
                <Button component={Link} to="/activity" search={{ tab: 'dead-letters', workflow_id: e.workflow_id } as never}
                  variant="default" size="xs">
                  Retry messages in Dead letters
                </Button>
              )}
              {canFix && !e.fixed_at && (
                <Button size="xs" variant="light" onClick={onFix} loading={fixing}>Mark as fixed</Button>
              )}
            </Group>
            {e.fixed_at && (
              <Text size="xs" c="dimmed">Marked fixed{e.fixed_by ? ` by ${e.fixed_by}` : ''} at {at(e.fixed_at)}</Text>
            )}
          </Stack>
      )}
    </Box>
  )
}

/**
 * Activity › Errors: every problem in every flow, in one list, each readable
 * where it stands: the flow and step, what went wrong, how often, and the way
 * to fix it. A problem is messages failing at one step for one cause, or a
 * flow that stopped on an error (internal/storage/workflow_errors.go).
 */
export function WorkflowErrorsPage() {
  const qc = useQueryClient()
  const { selectedVHost } = useVHost()
  const role = getSessionRole()
  const canFix = role === 'Administrator' || role === 'Editor'

  // A link from an alert or from Home names one problem with ?error=.
  const [linked] = useState(() => new URLSearchParams(window.location.search).get('error'))
  const [show, setShow] = useState<Show>(linked ? 'all' : 'fix')
  const [search, setSearch] = useState('')
  const [openIds, setOpenIds] = useState<Set<string>>(() => new Set(linked ? [linked] : []))

  const openQuery = useWorkflowErrors(selectedVHost, 'open')
  const allQuery = useWorkflowErrors(selectedVHost, 'all', 7)
  const now = new Date(useNow(true, 30_000))

  const summary = errorsSummary(openQuery.data?.data ?? [], now)
  const source = show === 'all' ? allQuery.data?.data : openQuery.data?.data
  const loading = show === 'all' ? allQuery.isLoading : openQuery.isLoading
  const q = search.trim().toLowerCase()
  const rows = useMemo(() => {
    const list = (source ?? []).filter((e) => (show === 'all' || needsFixing(e, now)) && (!q || matches(e, q)))
    return sortErrors(list, now)
  }, [source, show, q]) // eslint-disable-line react-hooks/exhaustive-deps

  const fix = useMutation({
    mutationFn: async (id: string) => {
      const res = await apiFetch(`/api/workflow-errors/${encodeURIComponent(id)}/fix`, { method: 'POST' })
      if (!res.ok) throw new Error((await res.text()) || `HTTP ${res.status}`)
    },
    onSuccess: () => {
      notifications.show({ color: 'green', title: 'Marked as fixed', message: 'It comes back here if it fails again.' })
      qc.invalidateQueries({ queryKey: ['workflow-errors'] })
    },
    onError: (err: Error) => notifications.show({ color: 'red', title: 'Could not mark it fixed', message: err.message }),
  })

  const toggle = (id: string) => setOpenIds((s) => {
    const next = new Set(s)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    return next
  })

  return (
    <Stack gap="md">
      <SimpleGrid component="section" aria-label="Errors summary" cols={{ base: 1, xs: 3 }}>
        <Tile id="failing" label="Flows failing now" value={summary.failingFlows.length} tone="err" />
        <Tile id="stopped" label="Flows stopped" value={summary.stoppedFlows.length} tone="err" />
        <Tile id="today" label="Messages failed today" value={summary.messagesToday} />
      </SimpleGrid>

      <FilterBar
        search={{ value: search, onChange: setSearch, placeholder: 'Search errors, flows and steps' }}
        filter={{ value: show, onChange: (v) => setShow(v as Show), options: SHOW_OPTIONS }}
      />

      {!loading && rows.length === 0
        ? (
          <Paper withBorder radius="md">
            <EmptyState
              title={q ? 'No errors match' : show === 'fix' ? 'Nothing is failing' : 'No errors in the last 7 days'}
              detail={q ? undefined : 'When messages fail in a flow, or a flow stops on an error, it is listed here with the way to fix it.'}
            />
          </Paper>
        )
        : (
          <Paper withBorder radius="md" style={{ overflow: 'hidden' }}>
            <Box component="ul" aria-label="Errors" m={0} p={0} style={{ listStyle: 'none' }}>
              {rows.map((e) => (
                <ErrorItem
                  key={e.id}
                  e={e}
                  now={now}
                  open={openIds.has(e.id)}
                  onToggle={() => toggle(e.id)}
                  canFix={canFix}
                  onFix={() => fix.mutate(e.id)}
                  fixing={fix.isPending && fix.variables === e.id}
                />
              ))}
            </Box>
          </Paper>
        )}
    </Stack>
  )
}
