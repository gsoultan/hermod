import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { AIConnectionsContext, type AIConnectionsReport } from '@/lib/aiConnections'
import { AIEmbedConfig } from '@/components/workflow/Transformation/configs/ai/AIEmbedConfig'
import { AIPromptConfig } from '@/components/workflow/Transformation/configs/ai/AIPromptConfig'
import { retrieveIssues } from '@/components/workflow/Transformation/configs/ai-retrieve/retrieveIssues'
import { agentIssues } from '@/components/workflow/Transformation/configs/ai-agent/agentTools'

const report: AIConnectionsReport = {
  vhost: 'tenant-a',
  residency: { restricted: true, regions: ['eu-*'] },
  connections: [
    { name: 'House model', provider: 'ollama', model: 'llama', place: 'self-hosted', allowed: true, used_by: [] },
    { name: 'Claude', provider: 'anthropic', place: '', allowed: false, used_by: [] },
  ],
}

let saved: Record<string, any> = {}

function renderStep(initial: Record<string, any>, r: AIConnectionsReport | null = report, Step: typeof AIPromptConfig | typeof AIEmbedConfig = AIPromptConfig) {
  saved = initial
  function Harness() {
    const [config, setConfig] = useState(initial)
    return <Step config={config} nodeId="n1" updateNodeConfig={(_id: string, patch: any) => setConfig((c: any) => (saved = { ...c, ...patch }))} />
  }
  render(
    <MantineProvider env="test">
      <AIConnectionsContext.Provider value={r}>
        <Harness />
      </AIConnectionsContext.Provider>
    </MantineProvider>,
  )
  return userEvent.setup()
}

const provider = () => screen.queryByRole('combobox', { name: /^provider/i })

describe('choosing a saved AI connection in a step', () => {
  // Only the model is a step's own beside a saved connection. What the step
  // held before belongs to another provider, and a typed key would be exported.
  it('stores the name and empties the settings it replaces', async () => {
    const user = renderStep({ provider: 'openai', model: 'old', apiKey: 'sk-typed', baseUrl: 'https://x', prompt: 'keep' })
    await user.click(screen.getByRole('combobox', { name: /^saved connection/i }))
    await user.click((await screen.findAllByRole('option', { name: /House model/, hidden: true }))[0])
    expect(saved).toMatchObject({ connection: 'House model', provider: '', model: '', apiKey: '', baseUrl: '', prompt: 'keep' })
    expect(provider()).toBeNull()
    expect(screen.queryByRole('combobox', { name: /api key secret/i })).toBeNull()
  })

  it('does the same for the fallback, under its own keys', async () => {
    const user = renderStep({ connection: 'House model', fallbackProvider: 'openai', fallbackModel: 'old' })
    await user.click(screen.getByRole('button', { name: /fallback provider/i }))
    await user.click(screen.getByRole('combobox', { name: /saved fallback connection/i, hidden: true }))
    await user.click((await screen.findAllByRole('option', { name: /^Claude ·/, hidden: true })).at(-1)!)
    expect(saved).toMatchObject({ connection: 'House model', fallbackConnection: 'Claude', fallbackProvider: '', fallbackModel: '' })
  })

  it('says when the vhost has no connection of that name', () => {
    renderStep({ connection: 'Gone' })
    expect(screen.getByText(/tenant-a has no AI connection named Gone/i)).toBeInTheDocument()
  })

  it('does not call a connection missing when the list could not be read', () => {
    renderStep({ connection: 'Gone' }, null)
    expect(screen.queryByText(/no AI connection named/i)).toBeNull()
    expect(screen.getByRole('combobox', { name: /^saved connection/i })).toHaveValue('Gone')
  })

  it('says when the data residency rule does not allow it', () => {
    renderStep({ connection: 'Claude' })
    expect(screen.getByText(/not allowed in this virtual host/i)).toBeInTheDocument()
  })

  it('offers no picker when nothing is saved, and says where to save one', () => {
    renderStep({}, { ...report, connections: [] })
    expect(screen.queryByRole('combobox', { name: /^saved connection/i })).toBeNull()
    expect(screen.getByRole('link', { name: 'AI connections' })).toHaveAttribute('href', '/connections?tab=ai')
    expect(provider()).toBeInTheDocument()
  })

  it('warns an embedding step about a saved provider that cannot embed', () => {
    renderStep({ connection: 'Claude' }, report, AIEmbedConfig)
    expect(screen.getByText(/cannot produce embeddings/i)).toBeInTheDocument()
  })

  it('asks Vertex for its location and project', async () => {
    const user = renderStep({ provider: 'vertex' })
    await user.type(screen.getByRole('combobox', { name: /^location/i }), 'eu')
    await user.type(screen.getByRole('textbox', { name: /^project id/i }), 'p')
    expect(saved).toMatchObject({ region: 'eu', project: 'p' })
  })
})

// workflow_validation_ai.go takes a saved connection in place of a provider.
describe('step checks with a saved connection', () => {
  it('asks for no provider', () => {
    expect(retrieveIssues({ connection: 'House model' }).map((i) => i.field)).not.toContain('provider')
    expect(agentIssues({ connection: 'House model', goal: 'g' }, []).map((i) => i.field)).toEqual(['tools'])
  })
})
