import { render, screen } from '@testing-library/react'
import { MantineProvider } from '@mantine/core'
import { describe, expect, it } from 'vitest'
import { ReleaseNotes } from '@/pages/system/ReleaseNotes'

// The page used to print the notes as they came: "## What's Changed" and a
// whole pull request URL on every line.
describe('ReleaseNotes', () => {
  it('shows a heading, a list of changes and each change\'s pull request as #N', () => {
    render(<MantineProvider><ReleaseNotes notes={"## What's Changed\n* Fix the header by @gsoultan in https://github.com/gsoultan/hermod/pull/508"} /></MantineProvider>)
    expect(screen.getByText("What's Changed")).toBeInTheDocument()
    expect(screen.queryByText(/##/)).not.toBeInTheDocument()
    expect(screen.getByRole('listitem')).toHaveTextContent('Fix the header #508')
    expect(screen.getByRole('link', { name: '#508' })).toHaveAttribute('href', 'https://github.com/gsoultan/hermod/pull/508')
  })
})
