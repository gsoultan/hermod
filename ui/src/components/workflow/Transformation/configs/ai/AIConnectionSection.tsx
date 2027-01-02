import { FormRow } from '@/components/common/FormRow'
import { Accordion, Alert, Autocomplete, Divider, NumberInput, Select, Stack, Switch, Text } from '@mantine/core'
import { TextInput } from '@/components/shared/ReferenceInputs'
import { IconInfoCircle } from '@tabler/icons-react'
import { useStepProvider } from '@/lib/aiConnections'
import { AICloudFields, type AICloudValues } from '../ai-connection/AICloudFields'
import { SavedConnectionField } from '../ai-connection/SavedConnectionField'
import { AIKeyField } from './AIKeyField'
import {
  modelPlaceholder,
  modelSuggestions,
  providerSelectData,
  requiresBaseUrl,
  showsBaseUrl,
  usesApiKey,
} from './aiProviders'

export interface AISectionProps {
  config: any
  nodeId: string
  updateNodeConfig: (id: string, config: any) => void
  /** The record's fields, offered in every value input. */
  fieldPaths?: string[]
}

interface AIConnectionSectionProps extends AISectionProps {
  /** Embedding calls take no token limit or temperature. */
  embedding?: boolean
  /** False for a node that keeps no answers (ai_agent). */
  cacheable?: boolean
  /** What the node's `timeout` bounds, when it is not one call (ai_agent: the whole run). */
  timeoutHint?: { placeholder: string; description: string; error?: string }
}

const GO_DURATION = /^(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))+$/

/** Numbers are saved as text: the engine reads them with core.GetConfigString. */
const asText = (v: string | number) => (v === '' ? '' : String(v))

const str = (v: unknown) => (typeof v === 'string' ? v : v == null ? '' : String(v))

const baseUrlPlaceholder = (provider: string | undefined) =>
  provider === 'ollama' ? 'http://localhost:11434/v1' : provider === 'mimir' ? 'http://mimir:8080' : 'https://your-server.example/v1'

const CONNECTION_KEYS = ['provider', 'model', 'baseUrl', 'apiKey', 'region', 'project', 'accessKeyId'] as const

const fallbackKey = (key: string) => `fallback${key.charAt(0).toUpperCase()}${key.slice(1)}`

/**
 * Choosing a saved connection empties the settings it replaces: the model
 * would otherwise be asked of a provider that does not have it, and a key
 * typed here would stay in the workflow unused.
 */
const chooseSaved = (name: string, key: (k: string) => string) =>
  Object.fromEntries([[key('connection'), name], ...CONNECTION_KEYS.map((k) => [key(k), ''])])

/** A cloud's fields as the fallback connection's keys. */
const asFallback = (patch: AICloudValues) =>
  Object.fromEntries(Object.entries(patch).map(([k, v]) => [fallbackKey(k), v]))

/**
 * Which model to call and how to reach it, shared by every AI node.
 *
 * Either a saved connection of the vhost, by name, or a provider set up here.
 * Keys are the camelCase ones genai.connection and genai.callOptions read; the
 * fallback connection uses the same keys prefixed with `fallback`.
 */
export function AIConnectionSection({ config, nodeId, updateNodeConfig, embedding = false, cacheable = true, timeoutHint }: AIConnectionSectionProps) {
  const set = (patch: Record<string, unknown>) => updateNodeConfig(nodeId, patch)
  const provider: string | undefined = config.provider || undefined
  const fallback: string | undefined = config.fallbackProvider || undefined
  const saved = str(config.connection)
  const savedFallback = str(config.fallbackConnection)
  const stepProvider = useStepProvider(config)
  const fallbackStepProvider = useStepProvider({ connection: savedFallback, provider: fallback })
  const timeout = str(config.timeout).trim()
  const timeoutError = timeout && !GO_DURATION.test(timeout)
    ? 'The timeout needs a unit, like 60s or 2m.'
    : timeoutHint?.error
  const cacheOn = config.cacheAnswers === true || config.cacheAnswers === 'true'
  const cacheTTL = str(config.cacheTTL).trim()

  return (
    <Stack gap="md">
      <Divider label="Model" labelPosition="center" />
      <SavedConnectionField
        label="Saved connection"
        ownLabel="Set up in this step"
        value={saved}
        onChange={(name) => set(chooseSaved(name, (k) => k))}
      />
      {saved ? (
        <Autocomplete
          label="Model"
          placeholder="The connection’s own model"
          data={modelSuggestions(stepProvider)}
          value={str(config.model)}
          onChange={(v) => set({ model: v })}
          description="Leave empty to use the model saved with the connection."
        />
      ) : (
        <>
          <FormRow>
            <Select
              label="Provider"
              placeholder="Choose a provider"
              data={providerSelectData}
              value={provider ?? null}
              onChange={(v) => set({ provider: v ?? '' })}
              allowDeselect={false}
              searchable
              required
            />
            <Autocomplete
              label="Model"
              placeholder={modelPlaceholder(provider)}
              data={modelSuggestions(provider)}
              value={str(config.model)}
              onChange={(v) => set({ model: v })}
              disabled={!provider}
              description="As the provider names it."
            />
          </FormRow>

          {!provider ? (
            <Alert icon={<IconInfoCircle size="1rem" />} color="blue" variant="light">
              <Text size="sm">
                Choose the AI provider first: Claude, ChatGPT, Gemini, a local Ollama, or any OpenAI-compatible
                server. Until then every message fails at this node.
              </Text>
            </Alert>
          ) : (
            <>
              {usesApiKey(provider) && (
                <AIKeyField
                  configKey="apiKey"
                  label="API key secret"
                  provider={provider}
                  value={config.apiKey}
                  onChange={set}
                />
              )}
              <AICloudFields provider={provider} values={config} onChange={(patch) => set({ ...patch })} />
              {showsBaseUrl(provider) && (
                <TextInput
                  label="Base URL"
                  placeholder={baseUrlPlaceholder(provider)}
                  value={str(config.baseUrl)}
                  onChange={(e) => set({ baseUrl: e.currentTarget.value })}
                  required={requiresBaseUrl(provider)}
                  description={
                    provider === 'ollama'
                      ? 'Where Ollama listens. Leave empty for http://localhost:11434/v1.'
                      : provider === 'mimir'
                        ? 'The mimir server’s address, as a model connected on the Machine Learning page has it; /v1 is added. The key is a mimir_… API key.'
                        : 'The server’s OpenAI-compatible API root, ending in /v1.'
                  }
                />
              )}
            </>
          )}
        </>
      )}

      <Accordion multiple variant="separated" chevronPosition="right">
        <Accordion.Item value="limits">
          <Accordion.Control>Limits &amp; timeout</Accordion.Control>
          <Accordion.Panel>
            <Stack gap="sm">
              <FormRow>
                <TextInput
                  label="Timeout"
                  placeholder={timeoutHint?.placeholder ?? '60s'}
                  value={str(config.timeout)}
                  onChange={(e) => set({ timeout: e.currentTarget.value })}
                  error={timeoutError}
                  description={timeoutHint?.description ?? 'How long one call may take, e.g. 60s or 2m.'}
                />
                {!saved && <NumberInput
                  label="Max concurrent calls"
                  placeholder="Provider default"
                  min={1}
                  allowDecimal={false}
                  value={str(config.maxConcurrency)}
                  onChange={(v) => set({ maxConcurrency: asText(v) })}
                  description="Calls this node makes at once."
                />}
              </FormRow>
              {!embedding && (
                <FormRow>
                  <NumberInput
                    label="Max tokens"
                    placeholder="Provider default"
                    min={1}
                    allowDecimal={false}
                    value={str(config.maxTokens)}
                    onChange={(v) => set({ maxTokens: asText(v) })}
                    description="Longest answer allowed."
                  />
                  <NumberInput
                    label="Temperature"
                    placeholder="Provider default"
                    min={0}
                    max={2}
                    step={0.1}
                    decimalScale={2}
                    value={str(config.temperature)}
                    onChange={(v) => set({ temperature: asText(v) })}
                    description="0 is most predictable."
                  />
                </FormRow>
              )}
              {!saved && !showsBaseUrl(provider) && (
                <TextInput
                  label="Base URL override"
                  placeholder="Provider default"
                  value={str(config.baseUrl)}
                  onChange={(e) => set({ baseUrl: e.currentTarget.value })}
                  description="Only for a proxy or gateway in front of the provider."
                />
              )}
            </Stack>
          </Accordion.Panel>
        </Accordion.Item>

        {cacheable && (
          <Accordion.Item value="cache">
            <Accordion.Control>Answer cache</Accordion.Control>
            <Accordion.Panel>
              <Stack gap="sm">
                <Switch
                  label="Reuse answers"
                  description={
                    embedding
                      ? 'The same text gets the same vector again, without paying for another call.'
                      : 'The same question with the same settings gets the same answer again, without paying for another call.'
                  }
                  checked={cacheOn}
                  onChange={(e) => set({ cacheAnswers: e.currentTarget.checked })}
                />
                {cacheOn && (
                  <TextInput
                    label="Keep answers for"
                    placeholder="1h"
                    value={str(config.cacheTTL)}
                    onChange={(e) => set({ cacheTTL: e.currentTarget.value })}
                    error={cacheTTL && !GO_DURATION.test(cacheTTL) ? 'The time needs a unit, like 30m or 24h.' : undefined}
                    description="E.g. 30m or 24h, at most 168h. Answers are kept in memory, so a restart empties the cache."
                  />
                )}
              </Stack>
            </Accordion.Panel>
          </Accordion.Item>
        )}

        <Accordion.Item value="fallback">
          <Accordion.Control>Fallback provider</Accordion.Control>
          <Accordion.Panel>
            <Stack gap="sm">
              <Text size="xs" c="dimmed">
                Used when the main provider fails or is unavailable. Leave empty for no fallback.
              </Text>
              <SavedConnectionField
                label="Saved fallback connection"
                ownLabel="None, or set up below"
                value={savedFallback}
                onChange={(name) => set(chooseSaved(name, fallbackKey))}
              />
              {savedFallback ? (
                <Autocomplete
                  label="Fallback model"
                  placeholder="The connection’s own model"
                  data={modelSuggestions(fallbackStepProvider)}
                  value={str(config.fallbackModel)}
                  onChange={(v) => set({ fallbackModel: v })}
                />
              ) : (
                <>
                  <FormRow>
                    <Select
                      label="Fallback provider"
                      placeholder="None"
                      data={providerSelectData}
                      value={fallback ?? null}
                      onChange={(v) => set({ fallbackProvider: v ?? '' })}
                      clearable
                      searchable
                    />
                    <Autocomplete
                      label="Fallback model"
                      placeholder={modelPlaceholder(fallback)}
                      data={modelSuggestions(fallback)}
                      value={str(config.fallbackModel)}
                      onChange={(v) => set({ fallbackModel: v })}
                      disabled={!fallback}
                    />
                  </FormRow>
                  {fallback && usesApiKey(fallback) && (
                    <AIKeyField
                      configKey="fallbackApiKey"
                      label="Fallback API key secret"
                      provider={fallback}
                      value={config.fallbackApiKey}
                      onChange={set}
                    />
                  )}
                  <AICloudFields
                    provider={fallback}
                    prefix="Fallback"
                    values={{
                      region: str(config.fallbackRegion),
                      project: str(config.fallbackProject),
                      accessKeyId: str(config.fallbackAccessKeyId),
                    }}
                    onChange={(patch) => set(asFallback(patch))}
                  />
                  {fallback && (
                    <TextInput
                      label="Fallback base URL"
                      placeholder={showsBaseUrl(fallback) ? baseUrlPlaceholder(fallback) : 'Provider default'}
                      value={str(config.fallbackBaseUrl)}
                      onChange={(e) => set({ fallbackBaseUrl: e.currentTarget.value })}
                      required={requiresBaseUrl(fallback)}
                    />
                  )}
                </>
              )}
            </Stack>
          </Accordion.Panel>
        </Accordion.Item>
      </Accordion>
    </Stack>
  )
}
