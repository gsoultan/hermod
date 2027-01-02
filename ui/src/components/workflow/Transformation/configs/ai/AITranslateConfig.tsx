import { FormRow } from '@/components/common/FormRow'
import { Divider, Input, SegmentedControl, Stack, Switch, Textarea } from '@mantine/core'
import { TextInput } from '@/components/shared/ReferenceInputs'
import { AIConnectionSection, type AISectionProps } from './AIConnectionSection'
import { DEFAULT_TRANSLATION_SUFFIX } from './translatedFields'

const str = (v: unknown) => (typeof v === 'string' ? v : Array.isArray(v) ? v.join(', ') : '')

/**
 * ai_translate: translate named fields of the record. Each translation goes
 * beside its original, under the same name with an ending, or in its place.
 */
export function AITranslateConfig({ config, nodeId, updateNodeConfig }: AISectionProps) {
  const set = (patch: Record<string, unknown>) => updateNodeConfig(nodeId, patch)
  const replace = config.replace === true || config.replace === 'true'

  return (
    <Stack gap="md">
      <AIConnectionSection config={config} nodeId={nodeId} updateNodeConfig={updateNodeConfig} />

      <Divider label="What to translate" labelPosition="center" />
      <TextInput
        label="Fields to translate"
        placeholder="e.g. title, body"
        value={str(config.fields)}
        onChange={(e) => set({ fields: e.currentTarget.value })}
        required
        error={str(config.fields).trim() === '' ? 'Name at least one field to translate.' : undefined}
        description="Comma-separated. Only these fields are sent to the model."
      />
      <FormRow>
        <TextInput
          label="Translate into"
          placeholder="e.g. English"
          value={str(config.targetLanguage)}
          onChange={(e) => set({ targetLanguage: e.currentTarget.value })}
          required
          error={str(config.targetLanguage).trim() === '' ? 'A language is required.' : undefined}
        />
        <TextInput
          label="Translate from"
          placeholder="Any language"
          value={str(config.sourceLanguage)}
          onChange={(e) => set({ sourceLanguage: e.currentTarget.value })}
          description="Optional. Set it when every record is in one language."
        />
      </FormRow>
      <Textarea
        label="Instructions"
        placeholder="e.g. Keep product names in English. Use a formal tone."
        value={str(config.instructions)}
        onChange={(e) => set({ instructions: e.currentTarget.value })}
        autosize
        minRows={2}
        description="Optional. Names to keep, tone, or terms to use."
      />

      <Divider label="Translation" labelPosition="center" />
      <Input.Wrapper label="Write translations">
        <SegmentedControl
          mt={4}
          fullWidth
          value={replace ? 'replace' : 'beside'}
          onChange={(v) => set({ replace: v === 'replace' })}
          data={[
            { label: 'Beside the originals', value: 'beside' },
            { label: 'Replace the originals', value: 'replace' },
          ]}
        />
      </Input.Wrapper>
      {!replace && (
        <TextInput
          label="Ending of the new fields"
          placeholder={DEFAULT_TRANSLATION_SUFFIX}
          value={str(config.suffix)}
          onChange={(e) => set({ suffix: e.currentTarget.value })}
          description={`Added to each field's name. Empty means ${DEFAULT_TRANSLATION_SUFFIX}, so title gives title${str(config.suffix).trim() || DEFAULT_TRANSLATION_SUFFIX}.`}
        />
      )}
      <TextInput
        label="Usage field"
        placeholder="Not recorded"
        value={str(config.usageField)}
        onChange={(e) => set({ usageField: e.currentTarget.value })}
        description="Optional. Records provider, model and token counts."
      />

      <Divider label="Data sent to the model" labelPosition="center" />
      <Switch
        label="Mask personal data"
        description="Mask emails, phone numbers, card numbers, IBANs and similar personal data before the text is sent."
        checked={config.maskPII === true}
        onChange={(e) => set({ maskPII: e.currentTarget.checked })}
      />
    </Stack>
  )
}
