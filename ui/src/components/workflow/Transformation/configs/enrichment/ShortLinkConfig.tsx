import { Alert, Button, Divider, NumberInput, Select, Stack, Text } from '@mantine/core'
import { IconAlertTriangle, IconCircleCheck, IconPlayerPlay } from '@tabler/icons-react'
import { TextInput } from '@/components/shared/ReferenceInputs'
import { TemplateField } from '@/components/shared/TemplateField'
import { FormRow } from '@/components/common/FormRow'
import type { APILookupTestOutcome } from './APILookupConfig'

interface ShortLinkConfigProps {
  config: Record<string, unknown>
  nodeId: string
  updateNodeConfig: (nodeId: string, patch: Record<string, unknown>) => void
  fieldPaths?: string[]
  testLookup?: () => void
  testing?: boolean
  lastTest?: APILookupTestOutcome | null
}

const str = (v: unknown) => (v == null ? '' : String(v))

const ON_ERROR = [
  { value: 'fail', label: 'Fail the record' },
  { value: 'original', label: 'Use the long address' },
]

/**
 * short_link: make a short link for an address in the record on the user's
 * short server (pkg/comm/transformer/lookup/short_link.go). The server and key
 * take secrets only, so a record can never choose where the key goes.
 */
export function ShortLinkConfig({
  config,
  nodeId,
  updateNodeConfig,
  fieldPaths = [],
  testLookup,
  testing,
  lastTest,
}: ShortLinkConfigProps) {
  const set = (patch: Record<string, unknown>) => updateNodeConfig(nodeId, patch)
  const missing = (v: unknown) => (str(v).trim() ? undefined : 'Required')

  return (
    <Stack gap="md">
      <TemplateField
        label="Long address"
        placeholder="https://example.com/orders/{{.after.id}}"
        value={str(config.url)}
        onChange={(url) => set({ url })}
        availableFields={fieldPaths}
        functions="token"
        required
        mono
        error={missing(config.url)}
        description="The address to shorten: a field, or text with fields in it."
      />

      <Divider label="Short server" labelPosition="center" />
      <FormRow cols={2}>
        <TemplateField
          label="Server address"
          placeholder="https://sho.rt"
          value={str(config.baseUrl)}
          onChange={(baseUrl) => set({ baseUrl })}
          required
          secretsOnly
          mono
          error={missing(config.baseUrl)}
          description="https, or http to localhost only."
        />
        <TemplateField
          label="API key"
          placeholder={'{{secret.SHORT_KEY}}'}
          value={str(config.apiKey)}
          onChange={(apiKey) => set({ apiKey })}
          required
          secretsOnly
          masked
          error={missing(config.apiKey)}
          description="Make one under API keys in short."
        />
      </FormRow>

      <Divider label="Link" labelPosition="center" />
      <FormRow cols={2}>
        <TemplateField
          label="Custom ending"
          placeholder="Random"
          value={str(config.alias)}
          onChange={(alias) => set({ alias })}
          availableFields={fieldPaths}
          functions="token"
          mono
          description="Must be different for each record, e.g. inv-{{.after.id}}."
        />
        <TemplateField
          label="Domain"
          placeholder="Main domain"
          value={str(config.host)}
          onChange={(host) => set({ host })}
          availableFields={fieldPaths}
          functions="token"
          mono
          description="Another domain verified in short, e.g. go.example.com."
        />
      </FormRow>
      <FormRow cols={2}>
        <NumberInput
          label="Expires after (days)"
          placeholder="Never"
          min={1}
          max={3650}
          allowDecimal={false}
          value={str(config.expiresInDays)}
          onChange={(v) => set({ expiresInDays: v === '' ? undefined : Number(v) })}
        />
        <TemplateField
          label="Link password"
          placeholder="None"
          value={str(config.password)}
          onChange={(password) => set({ password })}
          availableFields={fieldPaths}
          functions="token"
          masked
          description="Visitors must enter it to open the link."
        />
      </FormRow>

      <Divider label="Result" labelPosition="center" />
      <TextInput
        label="Target field"
        placeholder="short_url"
        value={str(config.targetField)}
        onChange={(e) => set({ targetField: e.currentTarget.value })}
        description="Receives the short address. The long one stays where it is."
      />
      <FormRow cols={2}>
        <Select
          label="When no link can be made"
          data={ON_ERROR}
          value={config.onLinkError === 'original' ? 'original' : 'fail'}
          onChange={(v) => set({ onLinkError: v || 'fail' })}
          allowDeselect={false}
          description="A wrong API key always fails."
        />
        <TextInput
          label="Timeout"
          placeholder="10s"
          value={str(config.timeout)}
          onChange={(e) => set({ timeout: e.currentTarget.value })}
          description="How long one link may take. At most 2m."
        />
      </FormRow>

      {testLookup && (
        <Stack gap={4}>
          <Button
            variant="light"
            color="teal"
            fullWidth
            leftSection={<IconPlayerPlay size="0.8rem" />}
            onClick={testLookup}
            onMouseDown={(e) => e.preventDefault()}
            loading={testing}
          >
            Test on the sample record
          </Button>
          <Text size="xs" c="dimmed">
            Checks the server and key, and makes no link. The same goes for previews and dry runs.
          </Text>
        </Stack>
      )}
      {lastTest && (
        <Alert
          variant="light"
          color={lastTest.ok ? 'green' : 'red'}
          icon={lastTest.ok ? <IconCircleCheck size="1rem" /> : <IconAlertTriangle size="1rem" />}
          title={lastTest.ok ? 'Last test succeeded' : 'Last test failed'}
          p="sm"
        >
          <Text size="xs" ff="monospace" style={{ whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>
            {lastTest.message}
          </Text>
        </Alert>
      )}
    </Stack>
  )
}
