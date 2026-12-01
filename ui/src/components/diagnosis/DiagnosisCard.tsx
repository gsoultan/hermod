import { useState } from 'react'
import {
  ActionIcon, Badge, Box, Button, Code, Collapse, CopyButton, Group, Paper, ScrollArea, SimpleGrid, Stack, Text,
  ThemeIcon, Tooltip, UnstyledButton,
} from '@mantine/core'
import {
  IconAlertTriangle, IconCheck, IconChevronDown, IconChevronRight, IconCircleX, IconClock, IconCopy, IconDatabase,
  IconInfoCircle, IconPencil, IconX,
} from '@tabler/icons-react'
import { CopyableSql, PlanFinding } from '@/components/queryplan/PlanFinding'
import type { LookupPlanFinding } from '@/lib/insights'
import type { Diagnosis, DiagnosisFact, DiagnosisFinding, DiagnosisStep } from '@/lib/diagnosis'

/** How many findings a step shows before "Show N more". */
const SHOWN = 3

const factIcon = {
  ok: <IconCheck size="0.9rem" color="var(--mantine-color-green-filled)" />,
  warn: <IconAlertTriangle size="0.9rem" color="var(--mantine-color-orange-filled)" />,
  err: <IconX size="0.9rem" color="var(--mantine-color-red-filled)" />,
}

function Fact({ fact }: { fact: DiagnosisFact }) {
  return (
    <Tooltip label={fact.label} withArrow>
      <Badge
        variant="default" size="lg" radius="xl" tt="none" fw={500}
        leftSection={fact.state ? factIcon[fact.state] : <IconInfoCircle size="0.9rem" />}
        style={{ maxWidth: '100%', height: 'auto', whiteSpace: 'normal', paddingBlock: 4 }}
      >
        {fact.value}
      </Badge>
    </Tooltip>
  )
}

/** One proposed index on a column the query compares through a function. */
function WrappedColumn({ finding }: { finding: DiagnosisFinding }) {
  const defeated = finding.defeats?.[0]?.split(' on ')[0]
  return (
    <Stack gap={4} py={8} data-plan-finding={finding.rule}>
      <Text size="sm">Compares <Code>{finding.expr ?? 'a function of the column'}</Code></Text>
      <Text size="xs" c="dimmed">
        {defeated
          ? <>Your index <Code>{defeated}</Code> cannot be used while the query wraps this column.</>
          : 'No index on this column covers how the query compares it.'}
      </Text>
      {finding.proposal && <CopyableSql label="Proposed index" sql={finding.proposal} copyLabel="Copy the SQL for this index" />}
    </Stack>
  )
}

function Finding({ finding }: { finding: DiagnosisFinding }) {
  if (finding.rule === 'wrapped_column' && finding.proposal) return <WrappedColumn finding={finding} />
  return <Box py={8}><PlanFinding finding={{ ...finding, detail: finding.detail ?? '' } as LookupPlanFinding} /></Box>
}

/** A step's findings, grouped by the table they are about. */
export function Findings({ findings }: { findings: DiagnosisFinding[] }) {
  const [all, setAll] = useState(false)
  const shown = all ? findings : findings.slice(0, SHOWN)
  const tables = [...new Set(findings.map((f) => f.table ?? ''))]
  return (
    <Paper withBorder radius="md" px="sm">
      {tables.map((table, i) => {
        const here = shown.filter((f) => (f.table ?? '') === table)
        if (here.length === 0) return null
        const total = findings.filter((f) => (f.table ?? '') === table).length
        return (
          <Box key={table || i} style={i > 0 ? { borderTop: '1px solid var(--mantine-color-default-border)' } : undefined}>
            {table && (
              <Group justify="space-between" gap="xs" pt={8} wrap="nowrap">
                <Group gap={6} wrap="nowrap" miw={0}>
                  <IconDatabase size="0.9rem" style={{ flex: 'none' }} />
                  <Text size="sm" fw={600} ff="monospace" truncate>{table}</Text>
                </Group>
                <Text size="xs" c="dimmed" style={{ flex: 'none' }}>{total === 1 ? '1 index' : `${total} indexes`}</Text>
              </Group>
            )}
            {here.map((f, j) => <Finding key={`${f.rule}-${j}`} finding={f} />)}
          </Box>
        )
      })}
      {findings.length > shown.length && (
        <Button variant="subtle" size="xs" fullWidth onClick={() => setAll(true)} style={{ borderTop: '1px solid var(--mantine-color-default-border)' }}>
          Show {findings.length - shown.length} more
        </Button>
      )}
    </Paper>
  )
}

export function CopyAll({ findings }: { findings: DiagnosisFinding[] }) {
  const sql = findings.map((f) => f.proposal).filter(Boolean) as string[]
  if (sql.length < 2) return null
  return (
    <CopyButton value={sql.join('\n\n')}>
      {({ copied, copy }) => (
        <Button variant="default" size="xs" onClick={copy}
          leftSection={copied ? <IconCheck size="0.9rem" /> : <IconCopy size="0.9rem" />}>
          {copied ? 'Copied' : `Copy all ${sql.length}`}
        </Button>
      )}
    </CopyButton>
  )
}

function StepAction({ step, editorHref }: { step: DiagnosisStep; editorHref?: string }) {
  if (!editorHref) return null
  if (step.kind === 'edit_query') {
    return (
      <Button component="a" href={editorHref} variant="light" size="xs" leftSection={<IconPencil size="0.9rem" />}
        aria-label="Open this step in the editor to change its query">
        Edit this step's query
      </Button>
    )
  }
  if (step.kind === 'raise_time_limit') {
    return (
      <Button component="a" href={editorHref} variant="default" size="xs" leftSection={<IconClock size="0.9rem" />}
        aria-label="Open this step in the editor to change its time limit">
        Change the time limit
      </Button>
    )
  }
  return null
}

function Step({ step, n, editorHref }: { step: DiagnosisStep; n: number; editorHref?: string }) {
  const findings = step.findings ?? []
  return (
    <Box component="li" aria-label={`Step ${n}: ${step.title}`} style={{ listStyle: 'none' }}>
      {step.alternative && (
        <Text size="xs" c="dimmed" fw={600} tt="uppercase" mb={6} ml={34}>Or, if the query has to stay as it is</Text>
      )}
      <Group align="flex-start" gap="sm" wrap="nowrap">
        <ThemeIcon variant="light" radius="xl" size={24} style={{ flex: 'none' }}>
          <Text size="xs" fw={700}>{n}</Text>
        </ThemeIcon>
        <Stack gap={6} miw={0} style={{ flex: 1 }}>
          <Group gap="xs" wrap="wrap">
            <Text size="sm" fw={600}>{step.title}</Text>
            {step.best && <Badge color="green" variant="light" size="sm">Best fix</Badge>}
          </Group>
          {step.detail && <Text size="sm" c="dimmed" style={{ overflowWrap: 'anywhere' }}>{step.detail}</Text>}
          <Group gap="xs">
            <StepAction step={step} editorHref={editorHref} />
            <CopyAll findings={findings} />
          </Group>
          {findings.length > 0 && <Findings findings={findings} />}
        </Stack>
      </Group>
    </Box>
  )
}

function TechnicalDetails({ details, error }: { details: DiagnosisFact[]; error?: string }) {
  const [open, setOpen] = useState(false)
  if (details.length === 0 && !error) return null
  return (
    <Box style={{ borderTop: '1px solid var(--mantine-color-default-border)' }}>
      <UnstyledButton onClick={() => setOpen((o) => !o)} aria-expanded={open} w="100%" px="md" py={10}>
        <Group justify="space-between">
          <Text size="sm" c="dimmed" fw={500}>Technical details and full error</Text>
          {open ? <IconChevronDown size="1rem" /> : <IconChevronRight size="1rem" />}
        </Group>
      </UnstyledButton>
      <Collapse expanded={open}>
        {open && (
          <Stack gap="sm" px="md" pb="md">
            {details.length > 0 && (
              <SimpleGrid cols={{ base: 2, sm: 4 }} spacing="xs">
                {details.map((d) => (
                  <Paper key={d.label} withBorder radius="sm" px="sm" py={6}>
                    <Text size="xs" c="dimmed">{d.label}</Text>
                    <Text size="sm" fw={600}>{d.value}</Text>
                  </Paper>
                ))}
              </SimpleGrid>
            )}
            {error && (
              <Stack gap={4}>
                <Group justify="space-between">
                  <Text size="xs" c="dimmed" fw={600} tt="uppercase">Full error</Text>
                  <CopyButton value={error}>
                    {({ copied, copy }) => (
                      <Tooltip label={copied ? 'Copied' : 'Copy'}>
                        <ActionIcon variant="subtle" color={copied ? 'teal' : 'gray'} size="sm" onClick={copy} aria-label="Copy the full error">
                          {copied ? <IconCheck size="0.9rem" /> : <IconCopy size="0.9rem" />}
                        </ActionIcon>
                      </Tooltip>
                    )}
                  </CopyButton>
                </Group>
                <ScrollArea.Autosize mah={200} type="auto">
                  <Code block style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{error}</Code>
                </ScrollArea.Autosize>
              </Stack>
            )}
          </Stack>
        )}
      </Collapse>
    </Box>
  )
}

/**
 * Why a step failed and what to do about it, laid out: what happened in a
 * line, the evidence as chips, the fixes as numbered steps with each piece of
 * SQL on its own to copy, and the figures and raw error behind a toggle.
 *
 * editorHref opens the flow's editor, where the step's query and time limit
 * are; without it the steps say what to change but offer no link.
 */
export function DiagnosisCard({ diagnosis, error, editorHref }: { diagnosis: Diagnosis; error?: string; editorHref?: string }) {
  const steps = diagnosis.steps ?? []
  return (
    <Paper withBorder radius="md" style={{ overflow: 'hidden' }} aria-label="What Hermod found" component="section">
      <Group align="flex-start" gap="sm" wrap="nowrap" p="md" bg="var(--mantine-color-red-light)">
        <IconCircleX size="1.25rem" color="var(--mantine-color-red-filled)" style={{ flex: 'none', marginTop: 2 }} />
        <Stack gap={2} miw={0}>
          <Text fw={600}>{diagnosis.headline}</Text>
          {diagnosis.summary && <Text size="sm">{diagnosis.summary}</Text>}
        </Stack>
      </Group>
      {(diagnosis.facts ?? []).length > 0 && (
        <Group gap="xs" px="md" py="sm" style={{ borderBottom: '1px solid var(--mantine-color-default-border)' }}>
          {diagnosis.facts!.map((f) => <Fact key={f.label + f.value} fact={f} />)}
        </Group>
      )}
      {steps.length > 0 && (
        <Stack gap="xs" px="md" py="sm">
          <Text size="xs" c="dimmed" fw={600} tt="uppercase">What to do</Text>
          <Stack gap="md" component="ol" m={0} p={0}>
            {steps.map((s, i) => <Step key={`${s.kind}-${i}`} step={s} n={i + 1} editorHref={editorHref} />)}
          </Stack>
        </Stack>
      )}
      <TechnicalDetails details={diagnosis.details ?? []} error={error} />
    </Paper>
  )
}

