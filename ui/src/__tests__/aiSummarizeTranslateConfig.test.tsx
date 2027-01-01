import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { renderHook } from '@testing-library/react'
import { useState } from 'react'
import type { Edge, Node } from '@xyflow/react'
import { describe, expect, it } from 'vitest'
import { AISummarizeConfig } from '@/components/workflow/Transformation/configs/ai/AISummarizeConfig'
import { AITranslateConfig } from '@/components/workflow/Transformation/configs/ai/AITranslateConfig'
import { ApprovalConfig } from '@/components/workflow/Transformation/configs/logic/ApprovalConfig'
import { useNodeContext } from '@/pages/workflows/WorkflowEditor/hooks/useNodeContext'
import { useWorkflowStore } from '@/pages/workflows/WorkflowEditor/store/useWorkflowStore'

let saved: Record<string, any> = {}

function Harness({ of: Config, initial }: { of: any; initial: Record<string, any> }) {
  const [config, setConfig] = useState(initial)
  return (
    <Config
      config={config}
      nodeId="n1"
      fieldPaths={['title', 'body']}
      updateNodeConfig={(_id: string, patch: any) => setConfig((c: any) => (saved = { ...c, ...patch }))}
    />
  )
}

const renderConfig = (of: any, initial: Record<string, any> = {}) => {
  saved = initial
  return render(
    <MantineProvider>
      <Harness of={of} initial={initial} />
    </MantineProvider>,
  )
}

const type = (label: RegExp | string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } })

describe('Summarize', () => {
  it('saves the settings the engine reads', async () => {
    renderConfig(AISummarizeConfig, { provider: 'openai' })
    await userEvent.click(screen.getByText('Bullet points'))
    expect(saved.style).toBe('bullets')
    type('Most bullet points', '5')
    type(/^Focus/, 'what it costs')
    type(/^Language/, 'Indonesian')
    type(/^Only send these fields/, 'body')
    type(/^Target field/, 'brief')
    expect(saved).toMatchObject({
      style: 'bullets', length: '5', focus: 'what it costs', language: 'Indonesian', inputFields: 'body', targetField: 'brief',
    })
  })

  it('has no length for a headline', () => {
    renderConfig(AISummarizeConfig, { style: 'headline' })
    expect(screen.queryByLabelText(/^Most/)).toBeNull()
  })

  it('counts sentences for a paragraph, which is the style when none is saved', () => {
    renderConfig(AISummarizeConfig)
    expect(screen.getByLabelText('Most sentences')).toBeInTheDocument()
  })
})

describe('Translate', () => {
  it('asks for the fields and the language, which the engine cannot do without', () => {
    renderConfig(AITranslateConfig)
    expect(screen.getByText('Name at least one field to translate.')).toBeInTheDocument()
    expect(screen.getByText('A language is required.')).toBeInTheDocument()
    type(/^Fields to translate/, 'title, body')
    type(/^Translate into/, 'French')
    expect(saved).toMatchObject({ fields: 'title, body', targetLanguage: 'French' })
    expect(screen.queryByText('A language is required.')).toBeNull()
  })

  it('offers an ending for the new fields only when the originals are kept', async () => {
    renderConfig(AITranslateConfig, { fields: 'title', targetLanguage: 'French' })
    type(/^Ending of the new fields/, '_fr')
    expect(saved.suffix).toBe('_fr')
    await userEvent.click(screen.getByText('Replace the originals'))
    expect(saved.replace).toBe(true)
    expect(screen.queryByLabelText(/^Ending of the new fields/)).toBeNull()
  })

  // `fields` already decides what is sent, and the engine reads no other list.
  it('offers masking but no second list of fields', () => {
    renderConfig(AITranslateConfig)
    expect(screen.getByLabelText(/^Mask personal data/)).toBeInTheDocument()
    expect(screen.queryByLabelText(/^Only send these fields/)).toBeNull()
  })
})

describe('fields a Translate step adds', () => {
  const offered = (config: Record<string, any>, cdc = false) => {
    const nodes = [
      { id: 'src', type: 'source', data: { ref_id: 'r1' } },
      { id: 'tr', type: 'transformation', data: { transType: 'ai_translate', ...config } },
      { id: 'next', type: 'transformation', data: { transType: 'set' } },
    ] as unknown as Node[]
    const edges = [{ id: 'e1', source: 'src', target: 'tr' }, { id: 'e2', source: 'tr', target: 'next' }] as Edge[]
    useWorkflowStore.setState({ nodes, edges, nodeSamples: {} })
    return renderHook(() => useNodeContext(nodes[2], null, [{ id: 'r1', config: { use_cdc: String(cdc) } }] as any, []))
      .result.current.availableFields.map((f: { path: string }) => f.path)
  }

  it('are offered to the next step under the names the engine writes', () => {
    expect(offered({ fields: 'title, body' })).toEqual(expect.arrayContaining(['title_translated', 'body_translated']))
    expect(offered({ fields: ['title'], suffix: '_fr' })).toContain('title_fr')
    expect(offered({ fields: 'after.title' }, true)).toContain('after.title_translated')
  })

  it('are none when the originals are replaced', () => {
    expect(offered({ fields: 'title', replace: true })).not.toContain('title_translated')
  })
})

describe('Approval', () => {
  it('takes a summary to show the person deciding', () => {
    renderConfig(ApprovalConfig, { form: {} })
    type(/^Summary to show/, '{{.summary}}')
    expect(saved).toEqual({ form: {}, brief: '{{.summary}}' })
  })
})
