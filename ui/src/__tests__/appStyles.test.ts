import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it, vi } from 'vitest'
import { createAppStylesLoader, rendersWithoutAppStyles } from '@/lib/appStyles'

// The sign-in pages ship a subset of Mantine's stylesheet
// (src/styles/mantinePublic.css) instead of all of it. Two ways that goes
// wrong without anyone noticing until a page looks broken: a component added
// to a sign-in page without its styles, and the subset's files in a different
// order than Mantine's own stylesheet, which changes which of two equal rules
// wins.

const ui = path.resolve(__dirname, '../..')
const mantine = path.join(ui, 'node_modules/@mantine/core')
const subset = fs.readFileSync(path.join(ui, 'src/styles/mantinePublic.css'), 'utf8')
const subsetFiles = [...subset.matchAll(/@mantine\/core\/styles\/([\w-]+)\.layer\.css/g)].map((m) => m[1])

/** Mantine's component files in the order its whole stylesheet lists them. */
function canonicalOrder(): string[] {
  const full = fs.readFileSync(path.join(mantine, 'styles.layer.css'), 'utf8')
  return fs.readdirSync(path.join(mantine, 'styles'))
    .filter((f) => f.endsWith('.layer.css'))
    .map((f) => {
      const body = fs.readFileSync(path.join(mantine, 'styles', f), 'utf8').trim()
        .replace(/^@layer mantine\s*\{/, '').replace(/\}\s*$/, '').trim()
      return { name: f.replace('.layer.css', ''), at: full.indexOf(body.slice(0, 200)) }
    })
    .sort((a, b) => a.at - b.at)
    .map((f) => f.name)
}

/** Components that take their styles from another component's file too. */
const ALSO_NEEDS: Record<string, string[]> = {
  TextInput: ['Input'],
  PasswordInput: ['Input', 'ActionIcon'],
  Button: ['UnstyledButton', 'Loader'],
  Alert: ['CloseButton'],
}

function mantineImports(file: string): string[] {
  const src = fs.readFileSync(path.join(ui, 'src', file), 'utf8')
  const block = src.match(/import\s*\{([^}]*)\}\s*from\s*'@mantine\/core'/)
  return block ? block[1].split(',').map((s) => s.trim()).filter(Boolean) : []
}

describe('the sign-in pages’ Mantine styles', () => {
  it('include every component the sign-in pages import', () => {
    const used = ['pages/auth/LoginPage.tsx', 'pages/auth/ForgotPasswordPage.tsx'].flatMap(mantineImports)
    const needed = new Set(used.flatMap((c) => [c, ...(ALSO_NEEDS[c] ?? [])]))
    const missing = [...needed].filter((c) => fs.existsSync(path.join(mantine, 'styles', `${c}.layer.css`)) && !subsetFiles.includes(c))
    expect(missing).toEqual([])
  })

  it('keep the order of Mantine’s own stylesheet', () => {
    const order = canonicalOrder()
    expect(subsetFiles).toEqual(order.filter((c) => subsetFiles.includes(c)))
  })

  it('start with the reset, variables and global rules', () => {
    expect(subsetFiles.slice(0, 3)).toEqual(['baseline', 'default-css-variables', 'global'])
  })
})

describe('rendersWithoutAppStyles', () => {
  it('lets only the sign-in pages render before the whole stylesheet loads', () => {
    expect(rendersWithoutAppStyles('/login')).toBe(true)
    expect(rendersWithoutAppStyles('/forgot-password')).toBe(true)
    expect(rendersWithoutAppStyles('/')).toBe(false)
    expect(rendersWithoutAppStyles('/setup')).toBe(false)
  })
})

describe('createAppStylesLoader', () => {
  it('loads once however often it is asked', async () => {
    const load = vi.fn(() => Promise.resolve())
    const get = createAppStylesLoader(load)
    await Promise.all([get(), get(), get()])
    expect(load).toHaveBeenCalledTimes(1)
  })

  it('tries again after a failed load', async () => {
    const load = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(undefined)
    const get = createAppStylesLoader(load)
    await expect(get()).rejects.toThrow('offline')
    await expect(get()).resolves.toBeUndefined()
    expect(load).toHaveBeenCalledTimes(2)
  })
})
