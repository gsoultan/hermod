import { Alert, Button, Code, CopyButton, Group, Paper, Stack, Text } from '@mantine/core'
import { IconAlertCircle, IconCheck, IconCopy, IconGauge } from '@tabler/icons-react'
import { PlanFinding, planCodeStyle, sortFindings } from '@/components/queryplan/PlanFinding'
import { suggestionCount, workSaved, type SpeedCheck } from '@/lib/speedCheck'

interface SpeedCheckPanelProps {
  result: SpeedCheck | null
  loading: boolean
  error: string | null
  /** The statement changed since the result was checked. */
  stale: boolean
  hasStatement: boolean
  onCheck: () => void
  onApply: (sql: string) => void
}

/**
 * The SQL builder's speed check: the statement planned on its database,
 * without running it, and read against the indexes of the tables it reads.
 * When the plan shows a condition that defeats an index and a rewrite means
 * the same rows, the whole statement comes back rewritten, to apply.
 */
export function SpeedCheckPanel({ result, loading, error, stale, hasStatement, onCheck, onApply }: SpeedCheckPanelProps) {
  const findings = sortFindings(result?.findings)
  const saved = result ? workSaved(result) : null
  const rewritesNotIn = findings.some((f) => f.rule === 'not_in_subquery' && f.rewrite)
  return (
    <Stack gap="sm">
      <Text size="xs" c="dimmed">
        Hermod checks the statement while you write it: how it is written, and on PostgreSQL how the database would run it
        against the tables&apos; indexes. Nothing is executed or changed.
      </Text>
      <Group gap="xs">
        <Button size="xs" variant="default" leftSection={<IconGauge size="0.9rem" />} onClick={onCheck} loading={loading} disabled={!hasStatement}>
          {result ? 'Check again' : 'Check speed'}
        </Button>
        {result && stale && <Text size="xs" c="dimmed">The statement changed since this check.</Text>}
      </Group>

      {error && (
        <Alert color="yellow" icon={<IconAlertCircle size="1rem" />} title="Could not check the statement">
          <Text size="xs" style={{ overflowWrap: 'anywhere' }}>{error}</Text>
        </Alert>
      )}

      {result?.rewritten && (
        <Paper withBorder radius="md" p="sm" data-speed-rewrite>
          <Stack gap="xs">
            <Text size="sm" fw={600}>A faster way to write it</Text>
            <Text size="xs" c="dimmed">
              {saved
                ? `The database estimates about ${saved.toLocaleString()} times less work for this version, for the same rows.`
                : rewritesNotIn
                  ? 'The same rows, written so the database can check each one against an index instead of the whole list.'
                  : 'The same rows, read through the index.'}
            </Text>
            <Group gap="xs">
              <Button size="xs" leftSection={<IconCheck size="0.9rem" />} onClick={() => onApply(result.rewritten!)}>
                Apply to the query
              </Button>
              <CopyButton value={result.rewritten}>
                {({ copied, copy }) => (
                  <Button size="xs" variant="default" leftSection={copied ? <IconCheck size="0.9rem" /> : <IconCopy size="0.9rem" />} onClick={copy}>
                    {copied ? 'Copied' : 'Copy'}
                  </Button>
                )}
              </CopyButton>
            </Group>
            <Code block style={planCodeStyle}>{result.rewritten}</Code>
            {rewritesNotIn && (
              <Text size="xs" c="dimmed">
                NOT EXISTS returns the same rows as NOT IN, and differs only when the subquery returns a NULL: NOT IN then
                returns no rows at all.
              </Text>
            )}

          </Stack>
        </Paper>
      )}

      {result && suggestionCount(result) === 0 && findings.length === 0 && (
        <Text size="sm" c="dimmed">
          {result.planned === false ? 'Nothing to improve in how the statement is written.' : 'The plan shows nothing to improve.'}
        </Text>
      )}
      {findings.map((f, i) => <PlanFinding key={`${f.rule}:${f.table ?? ''}:${i}`} finding={f} />)}

      {result && result.planned === false && (
        <Text size="xs" c="dimmed">
          Index advice needs a PostgreSQL query plan, which this database does not give Hermod. This advice comes from how the
          statement is written.
        </Text>
      )}
      {result && result.planned !== false && (
        <Text size="xs" c="dimmed">
          Planned without the message&apos;s values, as the engine&apos;s reused statement is. Estimates come from the
          database&apos;s statistics, so they are not timings.
        </Text>
      )}
    </Stack>
  )
}
