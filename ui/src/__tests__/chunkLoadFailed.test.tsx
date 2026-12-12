import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { MantineProvider } from '@mantine/core'
import { ChunkLoadFailed } from '@/components/layout/ChunkLoadFailed'

// After an upgrade the app ended on the router's bare "Something went wrong!
// Importing a module script failed." page: the error page and the layout it
// sits in are lazy too, so they failed to load the same way. This notice is
// part of the entry bundle, and its Reload clears what the browser stored.
describe('ChunkLoadFailed', () => {
  it('says Hermod was updated and reloads past the old build in one click', () => {
    const force = vi.fn()
    render(
      <MantineProvider>
        <ChunkLoadFailed force={force} />
      </MantineProvider>,
    )
    expect(screen.getByText('Hermod was updated')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Reload' }))
    expect(force).toHaveBeenCalledOnce()
  })
})
