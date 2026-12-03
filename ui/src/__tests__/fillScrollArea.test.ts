/**
 * A scroll area that fills a flex container goes through FillScrollArea.
 *
 * `<ScrollArea style={{ flex: 1 }}>` (or `flex={1}`) reads as "take the rest
 * and scroll", but a flex item does not shrink below its content without
 * min-height: 0. With a long list the scroll area grows to the list, has
 * nothing to scroll, and an ancestor's overflow: hidden cuts the bottom rows
 * off half drawn. The Last run panel beside a flow's canvas shipped like
 * that: 26 steps, 19 reachable, the 20th sliced in half, and no scrollbar.
 *
 * FillScrollArea carries the min-height (and min-width, for a row), so a
 * hand-written flex on a ScrollArea is the thing to catch. The rendered
 * behaviour is checked by ui/__tests__/run_panel_scroll_e2e.spec.ts.
 */
const sources = import.meta.glob('../**/*.tsx', {
  query: '?raw',
  import: 'default',
  eager: true,
}) as Record<string, string>

/** Opening tags of ScrollArea elements, attributes included. */
function scrollAreaTags(code: string): string[] {
  const tags: string[] = []
  const re = /<ScrollArea(?![\w.])/g
  let m: RegExpExecArray | null
  while ((m = re.exec(code))) {
    // Walk to the '>' that ends this tag, skipping braces and strings so an
    // arrow function or a comparison inside an attribute does not end it.
    let i = m.index + '<ScrollArea'.length
    let depth = 0
    let quote: string | null = null
    for (; i < code.length; i++) {
      const c = code[i]
      if (quote) {
        if (c === quote) quote = null
        continue
      }
      if (c === '"' || c === "'" || c === '`') { quote = c; continue }
      if (c === '{') depth++
      else if (c === '}') depth--
      else if (c === '>' && depth === 0) break
    }
    tags.push(code.slice(m.index, i + 1))
  }
  return tags
}

/** The tag sizes itself as a flex item: a flex style or the flex style prop. */
const flexes = (tag: string) => /\bflex\s*[:=]/.test(tag)

describe('scroll areas that fill a flex container', () => {
  it('reads the components it is guarding', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(100)
  })

  it('catches the hand-written form', () => {
    expect(scrollAreaTags('<ScrollArea style={{ flex: 1 }} p="xs">').filter(flexes)).toHaveLength(1)
    expect(scrollAreaTags('<ScrollArea flex={1}>').filter(flexes)).toHaveLength(1)
    expect(scrollAreaTags('<ScrollArea h={300} onScrollPositionChange={(p) => p.y > 0}>').filter(flexes)).toHaveLength(0)
    expect(scrollAreaTags('<ScrollArea.Autosize mah={300}>')).toHaveLength(0)
  })

  it('uses FillScrollArea instead of a flex ScrollArea', () => {
    const offenders: string[] = []
    for (const [file, code] of Object.entries(sources)) {
      if (file.includes('__tests__') || file.endsWith('/FillScrollArea.tsx')) continue
      for (const tag of scrollAreaTags(code)) {
        if (flexes(tag)) offenders.push(`${file}: ${tag.replace(/\s+/g, ' ').slice(0, 90)}`)
      }
    }
    expect(offenders, 'use FillScrollArea from @/components/common/FillScrollArea').toEqual([])
  })
})
