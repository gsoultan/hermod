import { useState } from 'react'
import { Alert, Button, Group, Paper, Radio, Stack, TagsInput, Text, Title } from '@mantine/core'
import { IconAlertCircle } from '@tabler/icons-react'
import { useMutation } from '@tanstack/react-query'
import { useConfirm } from '@/components/common/ConfirmProvider'
import {
  AI_PLACE_PATTERN, residencyAllows, residencyLabel, saveAIResidency, type AIConnectionsReport, type AIResidency,
} from '@/lib/aiConnections'

type Choice = 'any' | 'self-hosted' | 'regions'

/** Clouds name the same place differently, so a preset holds every spelling. */
const PRESETS: { label: string; regions: string[] }[] = [
  { label: 'Europe', regions: ['eu-*', 'europe-*'] },
  { label: 'United States', regions: ['us-*'] },
  { label: 'Asia Pacific', regions: ['ap-*', 'asia-*', 'australia-*'] },
]

const choiceOf = (r: AIResidency): Choice => (!r.restricted ? 'any' : r.regions?.length ? 'regions' : 'self-hosted')

interface ResidencyPanelProps {
  report: AIConnectionsReport
  /** Only an administrator decides where data may go. */
  readOnly: boolean
  onSaved: (report: AIConnectionsReport) => void
}

/** Where a vhost may send data for AI. Keyed by the saved rule, so a save starts the form again. */
export function ResidencyPanel({ report, readOnly, onSaved }: ResidencyPanelProps) {
  const confirm = useConfirm()
  const saved = report.residency
  const [choice, setChoice] = useState<Choice>(choiceOf(saved))
  const [regions, setRegions] = useState<string[]>(saved.regions ?? [])
  const [regionError, setRegionError] = useState<string | null>(null)
  const save = useMutation({ mutationFn: (r: AIResidency) => saveAIResidency(report.vhost, r), onSuccess: onSaved })

  const changeRegions = (next: string[]) => {
    setRegions(Array.from(new Set(next.map((r) => r.trim().toLowerCase()).filter(Boolean))))
    setRegionError(null)
  }

  const submit = async () => {
    const rule: AIResidency = choice === 'any' ? { restricted: false } : { restricted: true, regions: choice === 'regions' ? regions : [] }
    if (choice === 'regions') {
      const bad = regions.find((r) => !AI_PLACE_PATTERN.test(r))
      if (bad) return setRegionError(`"${bad}" is not a region. Use one such as eu-central-1, or a group such as eu-*.`)
      if (regions.length === 0) return setRegionError('Name at least one region.')
    }
    if (rule.restricted) {
      const stopped = report.connections.filter((c) => c.used_by.length > 0 && !residencyAllows(rule, c.place))
      const ok = await confirm({
        title: 'Limit where AI data may go',
        message: `Allow ${residencyLabel(rule)} in ${report.vhost}?`,
        consequence: stopped.length > 0
          ? `Flows that use ${stopped.map((c) => c.name).join(', ')} stop getting answers at once, and so does any AI step whose own provider is not allowed. Their messages take the error branch.`
          : 'Any AI step whose own provider is not allowed stops getting answers at once. Its messages take the error branch.',
        confirmLabel: 'Apply limit',
        danger: true,
      })
      if (!ok) return
    }
    save.mutate(rule)
  }

  const changed = choice !== choiceOf(saved) || (choice === 'regions' && [...regions].sort().join() !== [...(saved.regions ?? [])].sort().join())

  return (
    <Paper withBorder radius="md" p="lg">
      <Stack gap="md">
        <div>
          <Title order={3} size="h5">Data residency</Title>
          <Text size="sm" c="dimmed">
            Where this virtual host may send data for AI. A provider whose location cannot be told counts as not allowed.
          </Text>
        </div>
        {readOnly ? (
          <Text size="sm">
            Allowed: {residencyLabel(saved)}. Only an administrator can change this.
          </Text>
        ) : (
          <>
            <Radio.Group value={choice} onChange={(v) => setChoice(v as Choice)} aria-label="Where AI data may go">
              <Stack gap="sm">
                <Radio value="any" label="Anywhere" description="Any provider, wherever it handles data." />
                <Radio value="self-hosted" label="Only self-hosted" description="AI servers on your own network, such as Ollama or vLLM." />
                <Radio value="regions" label="Self-hosted, and these regions" description="Also providers that handle data in the regions you name." />
              </Stack>
            </Radio.Group>
            {choice === 'regions' && (
              <Stack gap="xs">
                <TagsInput
                  label="Regions"
                  placeholder={regions.length ? undefined : 'e.g. eu-central-1 or eu-*'}
                  description="A region as the cloud names it, or a group ending in -*. Press Enter after each."
                  value={regions}
                  onChange={changeRegions}
                  error={regionError}
                  splitChars={[',', ' ']}
                  acceptValueOnBlur
                  required
                />
                <Group gap="xs">
                  <Text size="xs" c="dimmed">Add</Text>
                  {PRESETS.map((p) => (
                    <Button key={p.label} size="compact-xs" variant="light" onClick={() => changeRegions([...regions, ...p.regions])}
                      disabled={p.regions.every((r) => regions.includes(r))}>
                      {p.label}
                    </Button>
                  ))}
                </Group>
              </Stack>
            )}
            {save.error && (
              <Alert color="red" icon={<IconAlertCircle size="1rem" />} title="The rule was not saved">
                {(save.error as Error).message}
              </Alert>
            )}
            <Group justify="flex-end">
              <Button onClick={submit} loading={save.isPending} disabled={!changed}>Save rule</Button>
            </Group>
          </>
        )}
      </Stack>
    </Paper>
  )
}
