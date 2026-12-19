import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'

// `any` switches type checking off for whatever it touches, and it spreads: a
// value read from an `any` is `any` too. The count is being cut down file by
// file, and this test keeps it from creeping back up between cuts.
//
// When you remove some, lower ANY_CEILING to the new count so the gain is kept.
// It is raised only for a reason written next to it.
const ANY_CEILING = 1015

// `any` in a type position: after a colon, `as`, `<`, a comma, a `|`, or an
// opening parenthesis. The word in prose and comments is not counted.
const TYPE_ANY = /(?::|\bas|<|,|\||\()\s*any\b(?![\w-])/g

const SRC = join(__dirname, '..')
const isProductionSource = (file: string) =>
  /\.(ts|tsx)$/.test(file) &&
  !/\.test\.tsx?$/.test(file) &&
  !/(^|[\\/])(__tests__|test)[\\/]/.test(file)

function countAny(): { total: number; worst: string[] } {
  const perFile: Array<[number, string]> = []
  for (const file of readdirSync(SRC, { recursive: true }) as string[]) {
    if (!isProductionSource(file)) continue
    const n = readFileSync(join(SRC, file), 'utf8').match(TYPE_ANY)?.length ?? 0
    if (n > 0) perFile.push([n, file])
  }
  perFile.sort((a, b) => b[0] - a[0])
  return {
    total: perFile.reduce((sum, [n]) => sum + n, 0),
    worst: perFile.slice(0, 5).map(([n, f]) => `${f} (${n})`),
  }
}

describe('any in production code', () => {
  it('counts type-position any and ignores the word in prose', () => {
    const sample = 'const a: any = 1; const b = x as any; let c: Array<any>; f(d: string, e: any)\n// any value'
    expect(sample.match(TYPE_ANY)?.length).toBe(4)
  })

  it(`stays at or under ${ANY_CEILING}`, () => {
    const { total, worst } = countAny()
    expect(total, `most in: ${worst.join(', ')}`).toBeLessThanOrEqual(ANY_CEILING)
  })
})
