import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { describe, expect, it, vi } from 'vitest'
import { ZKTecoADMSSourceConfig } from '@/components/workflow/Source/ZKTecoADMSSourceConfig'
import { SOURCE_TYPES } from '@/components/forms/SourceForm'
import { NODE_CATEGORIES } from '@/pages/workflows/WorkflowEditor/constants/nodeCategories'
import { requirementsFor } from '@/lib/connectorRequirements'

/**
 * The ZKTeco ADMS source (type zkteco_adms): clocks set to push to this
 * Hermod's /iclock/ address, accepted by serial number. Keys match the
 * factory's case "zkteco_adms": serials, time_zone, names, allow_from.
 */

const wrap = (ui: React.ReactNode) => render(<MantineProvider>{ui}</MantineProvider>)

describe('the ZKTeco ADMS source', () => {
  it('can be picked in the forms and the editor, and needs a serial number', () => {
    expect(SOURCE_TYPES.some((t) => t.value === 'zkteco_adms')).toBe(true)
    const palette = NODE_CATEGORIES.flatMap((c: any) => c.items.map((i: any) => `${i.type}:${i.subType}`))
    expect(palette).toContain('source:zkteco_adms')
    expect(requirementsFor('source', 'zkteco_adms').map((r) => r.key)).toEqual(['serials'])
  })

  it('tells the clock where to push and writes the factory keys', async () => {
    const updateConfig = vi.fn()
    const user = userEvent.setup()
    wrap(<ZKTecoADMSSourceConfig config={{}} updateConfig={updateConfig} />)
    expect(screen.getByText(window.location.hostname, { exact: false })).toBeInTheDocument()
    expect(screen.getByText('No biometric data is accepted')).toBeInTheDocument()

    fireEvent.change(screen.getByRole('textbox', { name: /^serial numbers/i }), { target: { value: 'CN8R2134500127, CN8R2134500128' } })
    expect(updateConfig).toHaveBeenLastCalledWith('serials', 'CN8R2134500127, CN8R2134500128')
    fireEvent.change(screen.getByRole('textbox', { name: /^allowed networks/i }), { target: { value: '192.168.10.0/24' } })
    expect(updateConfig).toHaveBeenLastCalledWith('allow_from', '192.168.10.0/24')
    await user.click(screen.getByRole('switch', { name: /put names on punches/i }))
    expect(updateConfig).toHaveBeenLastCalledWith('names', 'true')
  })

  it('shows a saved configuration', () => {
    wrap(<ZKTecoADMSSourceConfig config={{ serials: 'SN1', time_zone: 'Asia/Jakarta', names: 'true' }} updateConfig={() => {}} />)
    expect(screen.getByRole('textbox', { name: /^serial numbers/i })).toHaveValue('SN1')
    expect(screen.getByRole('switch', { name: /put names on punches/i })).toBeChecked()
    expect(screen.getByRole('combobox', { name: /^device time zone/i })).toHaveValue('Asia/Jakarta')
  })
})
