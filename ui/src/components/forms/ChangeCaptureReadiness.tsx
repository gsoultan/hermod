import { Code, Group, Paper, Stack, Text, ThemeIcon, Title } from '@mantine/core'
import { IconAlertTriangle, IconCheck, IconX } from '@tabler/icons-react'
import type { PreflightCheck, PreflightReport } from '@/lib/preflight'

const LOOK = {
  ok: { color: 'green', Icon: IconCheck, label: 'Passed' },
  warn: { color: 'yellow', Icon: IconAlertTriangle, label: 'Warning' },
  err: { color: 'red', Icon: IconX, label: 'Failed' },
} as const

function Line({ check }: { check: PreflightCheck }) {
  const { color, Icon, label } = LOOK[check.status]
  return (
    <Group align="flex-start" wrap="nowrap" gap="sm" py={6}>
      <ThemeIcon color={color} variant="light" size="sm" radius="xl" aria-label={label}>
        <Icon size="0.8rem" />
      </ThemeIcon>
      <Stack gap={4} style={{ minWidth: 0, flex: 1 }}>
        <Text size="sm" fw={500}>{check.title}</Text>
        {check.detail && <Text size="xs" c="dimmed">{check.detail}</Text>}
        {check.fix && <Code block style={{ whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>{check.fix}</Code>}
      </Stack>
    </Group>
  )
}

/**
 * What the source's database says about change capture, shown after Test:
 * each failing line with the command that fixes it, so a server that is not
 * set up is found here rather than when a flow first starts.
 */
export function ChangeCaptureReadiness({ report }: { report: PreflightReport }) {
  return (
    <Paper withBorder radius="md" p="md">
      <Stack gap={4}>
        <Title order={5}>Ready for change capture?</Title>
        {report.checks.map((c) => <Line key={c.title} check={c} />)}
        <Text size="xs" c="dimmed" mt="xs">
          A red line blocks saving with change capture on; you can still save the source as polling. Yellow lines are warnings.
        </Text>
      </Stack>
    </Paper>
  )
}
