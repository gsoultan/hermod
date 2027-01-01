import { FormRow } from '@/components/common/FormRow'
import { Divider, Input, NumberInput, SegmentedControl, Stack } from '@mantine/core'
import { TextInput } from '@/components/shared/ReferenceInputs'
import { AIConnectionSection, type AISectionProps } from './AIConnectionSection'
import { AIDataSection } from './AIDataSection'

const str = (v: unknown) => (typeof v === 'string' ? v : v == null ? '' : String(v))

/** Where the summary goes when Target Field is empty (genai.DefaultSummaryField). */
const DEFAULT_SUMMARY_FIELD = 'summary'

/**
 * ai_summarize: write a short summary of the record into one field. The
 * engine writes the prompt; this only says what shape the summary has and
 * what matters in it.
 */
export function AISummarizeConfig({ config, nodeId, updateNodeConfig }: AISectionProps) {
  const set = (patch: Record<string, unknown>) => updateNodeConfig(nodeId, patch)
  const style = str(config.style) || 'paragraph'

  return (
    <Stack gap="md">
      <AIConnectionSection config={config} nodeId={nodeId} updateNodeConfig={updateNodeConfig} />

      <Divider label="Summary" labelPosition="center" />
      <Input.Wrapper label="Style">
        <SegmentedControl
          mt={4}
          fullWidth
          value={style}
          onChange={(v) => set({ style: v })}
          data={[
            { label: 'Paragraph', value: 'paragraph' },
            { label: 'Bullet points', value: 'bullets' },
            { label: 'Headline', value: 'headline' },
          ]}
        />
      </Input.Wrapper>
      {style !== 'headline' && (
        <NumberInput
          label={style === 'bullets' ? 'Most bullet points' : 'Most sentences'}
          placeholder="3"
          min={1}
          max={20}
          allowDecimal={false}
          value={str(config.length)}
          onChange={(v) => set({ length: v === '' ? '' : String(v) })}
          description="1 to 20. Empty means 3."
        />
      )}
      <TextInput
        label="Focus"
        placeholder="e.g. what the customer wants and by when"
        value={str(config.focus)}
        onChange={(e) => set({ focus: e.currentTarget.value })}
        description="Optional. What the summary has to cover."
      />
      <FormRow>
        <TextInput
          label="Language"
          placeholder="Same as the input"
          value={str(config.language)}
          onChange={(e) => set({ language: e.currentTarget.value })}
          description="Optional. The language to write in, e.g. English."
        />
        <TextInput
          label="Target field"
          placeholder={DEFAULT_SUMMARY_FIELD}
          value={str(config.targetField)}
          onChange={(e) => set({ targetField: e.currentTarget.value })}
          description={`Field that receives the summary. Empty means ${DEFAULT_SUMMARY_FIELD}.`}
        />
      </FormRow>
      <TextInput
        label="Usage field"
        placeholder="Not recorded"
        value={str(config.usageField)}
        onChange={(e) => set({ usageField: e.currentTarget.value })}
        description="Optional. Records provider, model and token counts."
      />

      <AIDataSection config={config} nodeId={nodeId} updateNodeConfig={updateNodeConfig} />
    </Stack>
  )
}
