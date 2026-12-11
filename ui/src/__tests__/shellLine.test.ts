import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { createTheme } from '@mantine/core'
import { cssVariablesResolver } from '@/lib/cssVariablesResolver'

// The line between the sidebar, the top header and the page read as a hard
// rule: the shell drew it with --hermod-line, the same colour tables and cards
// use for their own borders, which stands out against the near-black sidebar.
// The shell now has a line of its own, one step closer to its background.

const vars = cssVariablesResolver(createTheme({}) as never)

function luminance(hex: string): number {
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
  const lin = (c: number) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b)
}

function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x)
  return (hi + 0.05) / (lo + 0.05)
}

describe('the shell line', () => {
  it.each(['light', 'dark'] as const)('is softer against the sidebar than a content border, in %s', (scheme) => {
    const s = vars[scheme] as Record<string, string>
    expect(s['--hermod-shell-line']).toBeDefined()
    expect(contrast(s['--hermod-shell-line'], s['--hermod-sidebar']))
      .toBeLessThan(contrast(s['--hermod-line'], s['--hermod-sidebar']))
  })

  it('is what the app shell draws its sidebar, header and bottom-tab edges with', () => {
    const css = readFileSync(resolve(__dirname, '../index.css'), 'utf8')
    expect(css).toMatch(/\.mantine-AppShell-root\s*\{\s*--app-shell-border-color:\s*var\(--hermod-shell-line\);/)
  })
})
