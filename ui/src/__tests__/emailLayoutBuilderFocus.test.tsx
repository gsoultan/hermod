import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { describe, expect, it, vi } from 'vitest'
import { EmailLayoutBuilder } from '@/components/forms/EmailLayoutBuilder'
import { ConfirmProvider } from '@/components/common/ConfirmProvider'

function renderBuilder() {
  return render(
    <MantineProvider>
      <ConfirmProvider>
        <EmailLayoutBuilder opened onClose={vi.fn()} onApply={vi.fn()} />
      </ConfirmProvider>
    </MantineProvider>,
  )
}

describe('Email layout builder', () => {
  // The block editor and the sidebar used to be components declared inside the
  // builder. Each render made them a new component type, so React unmounted
  // and remounted the whole properties panel on every keystroke: the field
  // being typed in lost focus after one character.
  // A block is selected on pointerdown, and the click that follows used to
  // bubble to the canvas, whose own click handler clears the selection, so a
  // block could never be selected with the mouse and its properties never showed.
  it('selects a block when it is clicked', async () => {
    const user = userEvent.setup()
    renderBuilder()
    await user.click(await screen.findByText('Welcome to Hermod'))
    expect(await screen.findByText('header Properties')).toBeInTheDocument()
  })

  it('keeps focus in a property field while typing', async () => {
    const user = userEvent.setup()
    renderBuilder()

    await user.click(await screen.findByText('Welcome to Hermod'))
    const title = await screen.findByLabelText('Title')
    await user.click(title)
    await user.keyboard('AB')

    const after = screen.getByLabelText('Title')
    expect(after).toBe(title)
    expect(after).toHaveFocus()
    expect(after).toHaveValue('Welcome to HermodAB')
  })
})
