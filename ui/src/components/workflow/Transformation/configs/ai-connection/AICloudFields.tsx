import { Autocomplete } from '@mantine/core'
import { FormRow } from '@/components/common/FormRow'
import { TextInput } from '@/components/shared/ReferenceInputs'
import { regionSuggestions, usesRegion } from '../ai/aiProviders'

export interface AICloudValues {
  region?: string
  project?: string
  accessKeyId?: string
}

interface AICloudFieldsProps {
  provider: string | undefined
  values: AICloudValues
  onChange: (patch: AICloudValues) => void
  /** Put before each label where two connections share a form: "Fallback". */
  prefix?: string
  regionError?: string | null
}

const TITLE: Record<string, string> = { region: 'Region', location: 'Location', project: 'Project ID', key: 'Access key ID' }

/** Where in Amazon Bedrock or Google Vertex AI a model is called, and as whom. */
export function AICloudFields({ provider, values, onChange, prefix, regionError }: AICloudFieldsProps) {
  if (!usesRegion(provider)) return null
  const label = (key: string) => (prefix ? `${prefix} ${key === 'project' || key === 'key' ? TITLE[key].charAt(0).toLowerCase() + TITLE[key].slice(1) : key}` : TITLE[key])
  const bedrock = provider === 'bedrock'
  return (
    <FormRow>
      <Autocomplete
        label={label(bedrock ? 'region' : 'location')}
        placeholder={bedrock ? 'e.g. eu-central-1' : 'e.g. europe-west4'}
        data={regionSuggestions(provider)}
        value={values.region ?? ''}
        onChange={(region) => onChange({ region: region.trim().toLowerCase() })}
        error={regionError}
        required
        description={bedrock ? 'The AWS region that is called.' : 'global gives no promise of where data is handled.'}
      />
      {bedrock ? (
        <TextInput
          label={label('key')}
          placeholder="Only with an AWS access key"
          value={values.accessKeyId ?? ''}
          onChange={(e) => onChange({ accessKeyId: e.currentTarget.value })}
          description="Leave empty for a Bedrock API key."
        />
      ) : (
        <TextInput
          label={label('project')}
          placeholder="From the service account"
          value={values.project ?? ''}
          onChange={(e) => onChange({ project: e.currentTarget.value })}
          description="Leave empty to use the key’s own project."
        />
      )}
    </FormRow>
  )
}
