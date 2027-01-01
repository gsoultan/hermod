import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { vi } from 'vitest'
import { ShortLinkConfig } from '@/components/workflow/Transformation/configs/enrichment/ShortLinkConfig'
import { TRANSFORM_CONFIGS } from '@/components/workflow/Transformation/configs/registry'
import { NODE_CATEGORIES } from '@/pages/workflows/WorkflowEditor/constants/nodeCategories'
import { guideFor } from '@/lib/transformationGuide'
import { transformationLabel } from '@/pages/workflows/WorkflowEditor/nodes/transformationLabel'

// The keys written here are the ones pkg/comm/transformer/lookup/short_link.go
// reads: baseUrl, apiKey, url, alias, host, password, expiresInDays,
// targetField, onLinkError, timeout.
describe('short_link editor', () => {
  const renderConfig = (config: any, extra: Record<string, unknown> = {}) => {
    const update = vi.fn()
    render(
      <MantineProvider>
        <ShortLinkConfig config={config} updateNodeConfig={update} nodeId="n1" {...extra} />
      </MantineProvider>,
    )
    return update
  }

  it.each([
    [/long address/i, 'url'],
    [/server address/i, 'baseUrl'],
    [/api key/i, 'apiKey'],
    [/custom ending/i, 'alias'],
    [/^domain/i, 'host'],
    [/link password/i, 'password'],
    [/target field/i, 'targetField'],
    [/timeout/i, 'timeout'],
  ])('writes %s under %s', async (label, key) => {
    const update = renderConfig({})
    await userEvent.type(screen.getByLabelText(label), 'x')
    expect(update).toHaveBeenLastCalledWith('n1', { [key]: 'x' })
  })

  it('hides the key and the link password', () => {
    renderConfig({})
    expect((screen.getByLabelText(/api key/i) as HTMLInputElement).type).toBe('password')
    expect((screen.getByLabelText(/link password/i) as HTMLInputElement).type).toBe('password')
  })

  it('writes the expiry as a number of days, and removes it when emptied', async () => {
    const update = renderConfig({ expiresInDays: 7 })
    await userEvent.clear(screen.getByLabelText(/expires after/i))
    expect(update).toHaveBeenLastCalledWith('n1', { expiresInDays: undefined })
    await userEvent.type(screen.getByLabelText(/expires after/i), '9')
    expect(update).toHaveBeenLastCalledWith('n1', { expiresInDays: 9 })
  })

  it('can pass the long address on when no link can be made', async () => {
    const update = renderConfig({})
    await userEvent.click(screen.getByRole('combobox', { name: /no link can be made/i }))
    await userEvent.click(await screen.findByText(/use the long address/i))
    expect(update).toHaveBeenLastCalledWith('n1', { onLinkError: 'original' })
  })

  it('marks what is missing', () => {
    renderConfig({})
    expect(screen.getAllByText('Required')).toHaveLength(3)
  })

  it('tests on the sample and says that no link is made', async () => {
    const testLookup = vi.fn()
    renderConfig({}, { testLookup, lastTest: { ok: true, message: 'Result for "short_url": "https://sho.rt/preview"' } })
    await userEvent.click(screen.getByRole('button', { name: /test/i }))
    expect(testLookup).toHaveBeenCalled()
    expect(screen.getByText(/makes no link/i)).toBeInTheDocument()
    expect(screen.getByText(/sho\.rt\/preview/)).toBeInTheDocument()
  })

  it('is registered, offered in the palette with its target field, labelled, and has a guide', () => {
    expect(TRANSFORM_CONFIGS.short_link).toBe(ShortLinkConfig)
    const item = NODE_CATEGORIES.flatMap((c: any) => c.items).find((i: any) => i.subType === 'short_link')
    expect(item?.defaults).toEqual({ targetField: 'short_url' })
    expect(transformationLabel('short_link')).toBe('Short Link')
    expect(guideFor('short_link').what).not.toBe('')
  })
})
