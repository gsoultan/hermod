import { useState } from 'react'
import { Alert, Autocomplete, Button, Group, Modal, NumberInput, Select, Stack, Text, TextInput } from '@mantine/core'
import { IconAlertCircle, IconCircleCheck, IconPlugConnected } from '@tabler/icons-react'
import { useMutation } from '@tanstack/react-query'
import { FormRow } from '@/components/common/FormRow'
import { SecretNamesContext } from '@/components/shared/TemplateField'
import { AICloudFields } from '@/components/workflow/Transformation/configs/ai-connection/AICloudFields'
import { AIKeyField } from '@/components/workflow/Transformation/configs/ai/AIKeyField'
import {
  modelPlaceholder, modelSuggestions, providerSelectData, requiresApiKey, requiresBaseUrl, showsBaseUrl, usesApiKey, usesRegion,
} from '@/components/workflow/Transformation/configs/ai/aiProviders'
import {
  AI_CONNECTION_NAME_PATTERN, AI_PLACE_PATTERN, aiConnectionNameRule, placeLabel, SELF_HOSTED, saveAIConnection,
  testAIConnection, type AIConnection, type AIConnectionsReport,
} from '@/lib/aiConnections'
import { useVHostSecretNames } from '@/lib/vhostSecrets'

interface AIConnectionFormModalProps {
  vhost: string
  /** The connection to change; none adds one. */
  connection?: AIConnection
  /** Names already taken in the vhost, so adding one never replaces another. */
  taken: string[]
  /** Only an administrator says where a provider handles data. */
  isAdmin: boolean
  onSaved: (report: AIConnectionsReport) => void
  onClose: () => void
}

type Errors = Partial<Record<'name' | 'provider' | 'api_key' | 'base_url' | 'region' | 'declared_location', string>>

/** What the server would refuse, said at the field. */
function check(c: AIConnection, adding: boolean, taken: string[]): Errors {
  const e: Errors = {}
  if (!AI_CONNECTION_NAME_PATTERN.test(c.name)) e.name = `Enter a name. ${aiConnectionNameRule}`
  else if (adding && taken.includes(c.name)) e.name = 'This virtual host already has a connection of that name.'
  if (!c.provider) e.provider = 'Choose a provider.'
  if (requiresApiKey(c.provider) && !c.api_key) e.api_key = 'Choose the secret that holds the key.'
  if (requiresBaseUrl(c.provider) && !c.base_url?.trim()) e.base_url = 'Enter the server’s address.'
  if (usesRegion(c.provider) && !c.region) e.region = 'Choose where it is called.'
  if (c.declared_location && !AI_PLACE_PATTERN.test(c.declared_location)) {
    e.declared_location = 'Enter a region such as eu-central-1, a group such as eu-*, or self-hosted.'
  }
  return e
}

/** Adds an AI connection to a vhost, or changes one. Steps refer to it by name, so the name stays. */
export function AIConnectionFormModal({ vhost, connection, taken, isAdmin, onSaved, onClose }: AIConnectionFormModalProps) {
  const adding = !connection
  const [form, setForm] = useState<AIConnection>(connection ?? { name: '', provider: '' })
  const [errors, setErrors] = useState<Errors>({})
  const secretNames = useVHostSecretNames(vhost)
  const provider = form.provider || undefined

  const save = useMutation({
    mutationFn: (c: AIConnection) => saveAIConnection(vhost, c),
    onSuccess: (report) => { onSaved(report); onClose() },
  })
  const test = useMutation({ mutationFn: (c: AIConnection) => testAIConnection(vhost, c) })

  const set = (patch: Partial<AIConnection>) => {
    setForm((f) => ({ ...f, ...patch }))
    setErrors((e) => Object.fromEntries(Object.entries(e).filter(([k]) => !(k in patch))))
    // The answer was about the settings as they were.
    test.reset()
  }

  // What one provider needs means nothing to another: a region or an address
  // carried over would be saved with it.
  const setProvider = (v: string) =>
    set({ provider: v, model: '', base_url: '', region: '', project: '', access_key_id: '', api_key: usesApiKey(v) ? form.api_key : '' })

  const current = (): AIConnection => ({ ...form, name: form.name.trim() })

  const submit = (event: React.FormEvent) => {
    event.preventDefault()
    const found = check(current(), adding, taken)
    setErrors(found)
    if (Object.keys(found).length === 0) save.mutate(current())
  }

  const runTest = () => {
    // A test needs no name yet.
    const { name: _name, ...found } = check(current(), adding, taken)
    setErrors(found)
    if (Object.keys(found).length === 0) test.mutate(current())
  }

  return (
    <Modal opened onClose={onClose} size="lg" centered title={adding ? 'Add AI connection' : `Edit ${connection.name}`}>
      <form onSubmit={submit} noValidate>
        <Stack gap="md">
          <Text size="sm" c="dimmed">
            {adding
              ? `Saved in the virtual host ${vhost}, for its own flows only.`
              : 'Flows that use it read the new settings within a few seconds.'}
          </Text>
          {adding && (
            <TextInput
              label="Name"
              description={`AI steps choose it by this name. ${aiConnectionNameRule}`}
              placeholder="Claude in Frankfurt"
              required
              value={form.name}
              onChange={(e) => set({ name: e.currentTarget.value })}
              error={errors.name}
              data-autofocus
            />
          )}
          <FormRow>
            <Select
              label="Provider"
              placeholder="Choose a provider"
              data={providerSelectData}
              value={provider ?? null}
              onChange={(v) => setProvider(v ?? '')}
              allowDeselect={false}
              searchable
              required
              error={errors.provider}
            />
            <Autocomplete
              label="Model"
              placeholder={modelPlaceholder(provider)}
              data={modelSuggestions(provider)}
              value={form.model ?? ''}
              onChange={(model) => set({ model })}
              disabled={!provider}
              description="Used by steps that name none of their own."
            />
          </FormRow>
          {provider && usesApiKey(provider) && (
            <SecretNamesContext.Provider value={secretNames}>
              <AIKeyField
                configKey="apiKey"
                label="API key secret"
                provider={provider}
                holder="connection"
                value={form.api_key}
                onChange={(patch) => set({ api_key: patch.apiKey ?? '' })}
                error={errors.api_key}
              />
            </SecretNamesContext.Provider>
          )}
          <AICloudFields
            provider={provider}
            values={{ region: form.region, project: form.project, accessKeyId: form.access_key_id }}
            onChange={(p) => set({
              ...('region' in p && { region: p.region }),
              ...('project' in p && { project: p.project }),
              ...('accessKeyId' in p && { access_key_id: p.accessKeyId }),
            })}
            regionError={errors.region}
          />
          {provider && (
            <TextInput
              label={showsBaseUrl(provider) ? 'Base URL' : 'Base URL override'}
              placeholder={provider === 'ollama' ? 'http://localhost:11434/v1' : provider === 'mimir' ? 'http://mimir:8080' : showsBaseUrl(provider) ? 'https://your-server.example/v1' : 'Provider default'}
              value={form.base_url ?? ''}
              onChange={(e) => set({ base_url: e.currentTarget.value })}
              required={requiresBaseUrl(provider)}
              error={errors.base_url}
              description={showsBaseUrl(provider) ? 'Where the server listens.' : 'Only for a proxy or gateway in front of the provider.'}
            />
          )}
          {provider && (
            <FormRow>
              <NumberInput
                label="Max concurrent calls"
                placeholder="No limit"
                min={1}
                max={1000}
                allowDecimal={false}
                value={form.max_concurrency || ''}
                onChange={(v) => set({ max_concurrency: typeof v === 'number' ? v : 0 })}
                description="Shared by every step that uses it, on each worker."
              />
              {!usesRegion(provider) && (isAdmin ? (
                <Autocomplete
                  label="Where it handles data"
                  placeholder="Worked out from the address"
                  data={[SELF_HOSTED, 'eu-*', 'us-*']}
                  value={form.declared_location ?? ''}
                  onChange={(v) => set({ declared_location: v.trim().toLowerCase() })}
                  error={errors.declared_location}
                  description="Only if your contract with the provider says so."
                />
              ) : form.declared_location ? (
                <TextInput label="Where it handles data" value={placeLabel(form.declared_location)} readOnly
                  description="Set by an administrator." />
              ) : null)}
            </FormRow>
          )}

          {test.data && (test.data.ok ? (
            <Alert color="green" icon={<IconCircleCheck size="1rem" />} title="The connection works">
              {test.data.model || form.model} answered in {test.data.latency_ms.toLocaleString()} ms.
            </Alert>
          ) : (
            <Alert color="red" icon={<IconAlertCircle size="1rem" />} title="The test failed">{test.data.error}</Alert>
          ))}
          {test.error && (
            <Alert color="red" icon={<IconAlertCircle size="1rem" />} title="The test did not run">{(test.error as Error).message}</Alert>
          )}
          {save.error && (
            <Alert color="red" icon={<IconAlertCircle size="1rem" />} title="The connection was not saved">
              {(save.error as Error).message}
            </Alert>
          )}
          <Group justify="space-between">
            <Button variant="light" leftSection={<IconPlugConnected size="1rem" />} onClick={runTest} loading={test.isPending}>
              Test connection
            </Button>
            <Group gap="sm">
              <Button variant="default" onClick={onClose}>Cancel</Button>
              <Button type="submit" loading={save.isPending}>Save connection</Button>
            </Group>
          </Group>
        </Stack>
      </form>
    </Modal>
  )
}
