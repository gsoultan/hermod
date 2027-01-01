import { Alert, Stack, Text } from '@mantine/core'
import { IconAlertTriangle } from '@tabler/icons-react'
import { pollingLimits } from '@/lib/polling'

interface PollingLimitsProps {
  type: string
  config?: Record<string, unknown>
}

/**
 * What a source that polls can miss, on its form and its Diagnosis tab.
 * Nothing fails when it happens, so this is the only place it is said.
 */
export function PollingLimits({ type, config }: PollingLimitsProps) {
  const limits = pollingLimits({ type, config })
  if (limits.length === 0) return null
  return (
    <Alert
      color={limits.some((l) => l.severe) ? 'red' : 'orange'}
      variant="light"
      icon={<IconAlertTriangle size="1rem" />}
      title="This source polls for new rows, so it can miss changes"
    >
      <Stack gap="xs">
        {limits.map((l) => (
          <Text key={l.title} size="sm"><b>{l.title}.</b> {l.detail}</Text>
        ))}
      </Stack>
    </Alert>
  )
}
