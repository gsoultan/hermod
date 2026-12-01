import { Divider, Stack, Title } from '@mantine/core'
import { ChangeCapture } from '@/components/connections/ChangeCapture'
import { SourceDiagnosis } from '@/components/connections/SourceDiagnosis'
import { cdcEngineOf } from '@/lib/cdcWatch'

/** Whether a source of this type has a Diagnosis tab. */
export function hasDiagnosis(sourceType?: string): boolean {
  return cdcEngineOf(sourceType) !== null
}

interface SourceDiagnosisTabProps {
  sourceId: string
  sourceType: string
  canCheck: boolean
}

/**
 * A source's Diagnosis tab: what keeps change log on its database first,
 * because a full disk takes every flow down, then, for PostgreSQL, the
 * connections and queries on it.
 */
export function SourceDiagnosisTab({ sourceId, sourceType, canCheck }: SourceDiagnosisTabProps) {
  return (
    <Stack gap="xl">
      <ChangeCapture sourceId={sourceId} canCheck={canCheck} />
      {sourceType === 'postgres' && (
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
