import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MantineProvider } from '@mantine/core'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { http, HttpResponse } from 'msw'
import { vi } from 'vitest'
import { TransformationForm } from '@/components/forms/TransformationForm'
import { AIConnectionSection } from '@/components/workflow/Transformation/configs/ai/AIConnectionSection'
import { VHostProvider } from '@/context/VHostContext'
import { formatCost, formatMoney, previewCallsAI, previewUsage, type AIEstimate } from '@/lib/aiCost'
import { server, signInAs } from '../test/setupTests'

vi.mock('@tanstack/react-router', () => ({ Link: (props: any) => <button {...props} /> }))

const estimate = (over: Partial<AIEstimate> = {}): AIEstimate => ({
  provider: 'openai', model: 'm', input_tokens: 120, max_output_tokens: 4096, cached: false,
  priced: true, currency: 'USD', min_cost_micros: 360, max_cost_micros: 61800, ...over,
})

function openNode(transType: string, config: Record<string, unknown> = {}) {
  signInAs()
  const input = { text: 'hi', metadata: { _hermod_ai_calls: '1', _hermod_ai_cost_micros: '5000', _hermod_ai_priced_calls: '1' } }
  return render(
    <MantineProvider>
      <QueryClientProvider client={new QueryClient()}>
        <VHostProvider>
          <TransformationForm
            selectedNode={{ id: 'n1', type: 'transformation', data: { transType, provider: 'openai', prompt: 'x', ...config } } as any}
            updateNodeConfig={() => {}}
            availableFields={[]}
            incomingPayload={input}
            sinkSchema={{}}
          />
        </VHostProvider>
      </QueryClientProvider>
    </MantineProvider>,
  )
}

describe('previewing an AI node', () => {
  // An AI node was previewed a second after every edit, and each of those
  // previews was a real call the vhost paid for.
  it('shows what a run costs and calls nothing until Run Preview is pressed', async () => {
    let previews = 0
    let asked: any
    server.use(
      http.post('/api/transformations/estimate', async ({ request }) => {
        asked = await request.json()
        return HttpResponse.json(estimate())
      }),
      http.post('/api/transformations/test', () => {
        previews++
        return HttpResponse.json({
          ai_output: 'ok',
          metadata: {
            _hermod_ai_calls: '2', _hermod_ai_input_tokens: '118', _hermod_ai_output_tokens: '12',
            _hermod_ai_priced_calls: '2', _hermod_ai_cost_micros: '5534', _hermod_ai_cost_currency: 'USD',
          },
        })
      }),
    )
    openNode('ai_prompt')

    expect(await screen.findByText(/One run costs between 0\.00036 and 0\.06 USD \(about 120 tokens in, up to 4,096 out\)/, {}, { timeout: 4000 })).toBeInTheDocument()
    expect(asked.transformation.type).toBe('ai_prompt')
    await act(() => new Promise((r) => setTimeout(r, 1300)))
    expect(previews).toBe(0)

    fireEvent.click(screen.getByRole('button', { name: /run preview/i }))
    // The input had already been through a priced call; only this one is shown.
    expect(await screen.findByText('Last run: 118 in · 12 out · 0.00053 USD')).toBeInTheDocument()
    expect(previews).toBe(1)
  })

  it.each([
    ['no price set', { priced: false, currency: undefined, min_cost_micros: 0, max_cost_micros: 0 }, /One run: about 120 tokens in/],
    ['a kept answer', { cached: true, min_cost_micros: 0, max_cost_micros: 0 }, /The next run is free/],
  ])('says so with %s', async (_, over, text) => {
    server.use(http.post('/api/transformations/estimate', () => HttpResponse.json(estimate(over))))
    openNode('ai_prompt')
    expect(await screen.findByText(text, {}, { timeout: 4000 })).toBeInTheDocument()
    expect(screen.queryAllByRole('link', { name: /set the model's price/i })).toHaveLength('priced' in over ? 1 : 0)
  })

  // A step on a saved connection has no provider of its own.
  it('estimates a step on a saved connection', async () => {
    server.use(http.post('/api/transformations/estimate', () => HttpResponse.json(estimate())))
    openNode('ai_prompt', { provider: '', connection: 'main' })
    expect(await screen.findByText(/One run costs between/, {}, { timeout: 4000 })).toBeInTheDocument()
  })

  it('says why a node cannot be estimated', async () => {
    server.use(http.post('/api/transformations/estimate', () => HttpResponse.json({ error: 'Cannot estimate this node: a prompt is required' }, { status: 422 })))
    openNode('ai_prompt')
    await waitFor(() => expect(screen.getByTestId('preview-cost')).toHaveTextContent('a prompt is required'), { timeout: 4000 })
  })

  it.each(['ai_summarize', 'ai_translate'])('%s runs only on demand and is estimated', async (transType) => {
    let previews = 0
    server.use(
      http.post('/api/transformations/estimate', () => HttpResponse.json(estimate())),
      http.post('/api/transformations/test', () => { previews++; return HttpResponse.json({}) }),
    )
    openNode(transType, { fields: 'text', targetLanguage: 'French' })
    expect(await screen.findByText(/One run costs between/, {}, { timeout: 4000 })).toBeInTheDocument()
    await act(() => new Promise((r) => setTimeout(r, 1300)))
    expect(previews).toBe(0)
  })

  it('asks for no estimate of a node whose calls are not known beforehand', async () => {
    let asked = 0
    server.use(http.post('/api/transformations/estimate', () => { asked++; return HttpResponse.json(estimate()) }))
    openNode('ai_retrieve')
    expect(await screen.findByText(/Each run calls the AI provider/)).toBeInTheDocument()
    await act(() => new Promise((r) => setTimeout(r, 900)))
    expect(asked).toBe(0)
  })
})

describe('the answer cache setting', () => {
  const show = (config: any, props = {}) => {
    const update = vi.fn()
    render(
      <MantineProvider>
        <QueryClientProvider client={new QueryClient()}>
          <VHostProvider><AIConnectionSection config={{ provider: 'ollama', ...config }} nodeId="n" updateNodeConfig={update} {...props} /></VHostProvider>
        </QueryClientProvider>
      </MantineProvider>,
    )
    return update
  }

  it('is off by default and turns on', () => {
    const update = show({})
    fireEvent.click(screen.getByText('Answer cache'))
    const sw = screen.getByRole('switch', { name: /reuse answers/i, hidden: true })
    expect(sw).not.toBeChecked()
    fireEvent.click(sw)
    expect(update).toHaveBeenCalledWith('n', { cacheAnswers: true })
  })

  it('refuses a time with no unit', () => {
    show({ cacheAnswers: true, cacheTTL: '30' })
    expect(screen.getByText(/The time needs a unit/)).toBeInTheDocument()
  })

  it('is not offered to an agent', () => {
    show({}, { cacheable: false })
    expect(screen.queryByText('Answer cache')).not.toBeInTheDocument()
  })
})

describe('aiCost', () => {
  it('keeps an amount under a cent readable', () => {
    expect(formatMoney(0.000105, 'USD')).toBe('0.00011 USD')
    expect(formatMoney(0.0000004)).toBe('0.0000004')
    expect(formatMoney(0)).toBe('0.00')
    expect(formatMoney(12.345, 'EUR')).toBe('12.35 EUR')
  })

  it('says "at least" when only some calls had a price', () => {
    const ai = { calls: 2, input_tokens: 1, output_tokens: 1, cost_micros: 20000, currency: 'USD' }
    expect(formatCost({ ...ai, priced_calls: 2 })).toBe('0.02 USD')
    expect(formatCost({ ...ai, priced_calls: 1 })).toBe('at least 0.02 USD')
    expect(formatCost({ ...ai, priced_calls: 0 })).toBeNull()
  })

  it('reads an AI step inside a pipeline', () => {
    expect(previewCallsAI('pipeline', { steps: JSON.stringify([{ transType: 'set' }, { transType: 'ai_prompt' }]) })).toBe(true)
    expect(previewCallsAI('pipeline', { steps: JSON.stringify([{ transType: 'set' }]) })).toBe(false)
    expect(previewCallsAI('pipeline', { steps: '{' })).toBe(false)
    expect(previewCallsAI('set', {})).toBe(false)
  })

  it('counts a kept answer as no call', () => {
    expect(previewUsage({ metadata: { _hermod_ai_cache_hits: '1' } }, {})).toMatchObject({ calls: 0, cache_hits: 1 })
    expect(previewUsage({ a: 1 }, null)).toBeNull()
  })
})
