import { Divider, Stack, Title } from '@mantine/core'
import { ChangeCapture } from '@/components/connections/ChangeCapture'
import { PollingLimits } from '@/components/connections/PollingLimits'
import { SourceDiagnosis } from '@/components/connections/SourceDiagnosis'
import { cdcEngineOf } from '@/lib/cdcWatch'
import { pollingLimits } from '@/lib/polling'

interface Diagnosable { type: string; config?: Record<string, unknown> }

/** Whether a source has a Diagnosis tab: its database can be checked, or it polls and can miss changes. */
export function hasDiagnosis(source?: Diagnosable | null): boolean {
  return !!source && (cdcEngineOf(source.type, source.config) !== null || pollingLimits(source).length > 0)
}

interface SourceDiagnosisTabProps {
  sourceId: string
  source: Diagnosable
  canCheck: boolean
}

/**
 * A source's Diagnosis tab: what polling can miss when it polls, what keeps change log on its database 
 * because a full disk takes every flow down, and, for PostgreSQL, the
 * connections and queries on it.
 */
export function SourceDiagnosisTab({ sourceId, source, canCheck }: SourceDiagnosisTabProps) {
  return (
    <Stack gap="xl">
      <PollingLimits type={source.type} config={source.config} />
      {cdcEngineOf(source.type, source.config) && <ChangeCapture sourceId={sourceId} canCheck={canCheck} />}
      {source.type === 'postgres' && (
        <>
          <Divider />
          <Stack gap="md">
            <Title order={4}>Connections and queries</Title>
            <SourceDiagnosis sourceId={sourceId} canCheck={canCheck} />
          </Stack>
        </>
      )}
    </Stack>
  )
}
