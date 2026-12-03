import { describe, it, expect } from 'vitest'
import { layoutPositions } from '@/workers/layoutPositions'

// Tidy up laid every step out as a 250x100 box. A step with several ways out
// is taller than that (a Switch with four cases is about 230px), so the step
// placed under it landed on top of its branch rows. Steps are now laid out at
// the size they were drawn.
describe('layoutPositions', () => {
  it('keeps steps in the same column apart by their measured heights', () => {
    const out = layoutPositions({
      id: 1,
      direction: 'LR',
      nodes: [
        { id: 'src' },
        { id: 'tall', width: 260, height: 240 },
        { id: 'below', width: 260, height: 84 },
      ],
      edges: [{ source: 'src', target: 'tall' }, { source: 'src', target: 'below' }],
    })
    const at = Object.fromEntries(out.nodes.map((n) => [n.id, n]))
    const [top, bottom] = at.tall.y < at.below.y ? [at.tall, { ...at.below }] : [at.below, at.tall]
    const topHeight = top === at.tall ? 240 : 84
    expect(bottom.y).toBeGreaterThanOrEqual(top.y + topHeight)
  })

  it('places a step by its top-left corner', () => {
    const out = layoutPositions({ id: 2, direction: 'LR', nodes: [{ id: 'a', width: 200, height: 80 }], edges: [] })
    expect(out.nodes[0]).toEqual({ id: 'a', x: 0, y: 0 })
  })
})

type Box = { id: string; x: number; y: number; w: number; h: number }

// The shape of the flow Tidy up flattened into one line: per table a lookup,
// a "has data" Condition whose True branch runs an Execute SQL, then the next
// table. Sizes are the cards' drawn sizes.
function syncFlow(groups: number) {
  const nodes: { id: string; width: number; height: number }[] = [{ id: 'src', width: 270, height: 84 }]
  const edges: { source: string; target: string }[] = []
  let prev = 'src'
  for (let i = 0; i < groups; i++) {
    nodes.push(
      { id: `sel${i}`, width: 260, height: 84 },
      { id: `has${i}`, width: 280, height: 170 },
      { id: `exec${i}`, width: 250, height: 84 },
    )
    edges.push({ source: prev, target: `sel${i}` }, { source: `sel${i}`, target: `has${i}` }, { source: `has${i}`, target: `exec${i}` })
    prev = `exec${i}`
  }
  nodes.push({ id: 'sink', width: 260, height: 84 })
  edges.push({ source: prev, target: 'sink' })
  return { nodes, edges }
}

function boxes(req: Parameters<typeof layoutPositions>[0]): Box[] {
  const size = new Map(req.nodes.map((n) => [n.id, n]))
  return layoutPositions(req).nodes.map((p) => ({ id: p.id, x: p.x, y: p.y, w: size.get(p.id)!.width!, h: size.get(p.id)!.height! }))
}

const overlap = (a: Box, b: Box) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h

describe('layoutPositions on a large flow', () => {
  // 22 tables in a row laid out as one line some 30,000px wide and one card
  // tall: at a size where the cards could be read only a sliver of the flow fit
  // on screen. A long flow now wraps into rows, like lines of text.
  it('wraps a long flow into rows instead of one line', () => {
    const req = { id: 3, direction: 'LR' as const, ...syncFlow(22) }
    const b = boxes(req)
    const w = Math.max(...b.map((n) => n.x + n.w)) - Math.min(...b.map((n) => n.x))
    const h = Math.max(...b.map((n) => n.y + n.h)) - Math.min(...b.map((n) => n.y))
    expect(w / h).toBeLessThanOrEqual(3)
    expect(new Set(b.map((n) => Math.round(n.y))).size).toBeGreaterThan(1)
  })

  it('never puts one card on another', () => {
    const b = boxes({ id: 4, direction: 'LR', ...syncFlow(22) })
    for (let i = 0; i < b.length; i++)
      for (let j = i + 1; j < b.length; j++) expect(overlap(b[i], b[j]), `${b[i].id} on ${b[j].id}`).toBe(false)
  })

  // The rate label and the add buttons sit on the line between two steps. At
  // dagre's default 50px they were squashed between the cards.
  it('leaves room on every line for its label', () => {
    const req = { id: 5, direction: 'LR' as const, ...syncFlow(22) }
    const at = new Map(boxes(req).map((n) => [n.id, n]))
    for (const e of req.edges) {
      const s = at.get(e.source)!, t = at.get(e.target)!
      if (t.x > s.x) expect(t.x - (s.x + s.w), `${e.source} -> ${e.target}`).toBeGreaterThanOrEqual(80)
    }
  })

  it('keeps a short flow on one row', () => {
    const b = boxes({ id: 6, direction: 'LR', ...syncFlow(2) })
    const centres = new Set(b.map((n) => Math.round(n.y + n.h / 2)))
    expect(centres.size).toBe(1)
  })

  it('gives parallel branches lanes of their own', () => {
    const nodes = [{ id: 'src', width: 260, height: 84 }]
    const edges: { source: string; target: string }[] = []
    for (const lane of ['a', 'b', 'c']) {
      let prev = 'src'
      for (let i = 0; i < 3; i++) {
        nodes.push({ id: `${lane}${i}`, width: 260, height: 84 })
        edges.push({ source: prev, target: `${lane}${i}` })
        prev = `${lane}${i}`
      }
    }
    const at = new Map(boxes({ id: 7, direction: 'LR', nodes, edges }).map((n) => [n.id, n]))
    const lanes = new Set(['a', 'b', 'c'].map((l) => Math.round(at.get(`${l}2`)!.y)))
    expect(lanes.size).toBe(3)
  })
})

// dagre 0.8 finds graphlib and lodash with `require`, and failing that on
// `window`. Vite 8 bundles it as ESM, where there is no `require`, so the
// bundle read `window.graphlib`: in the layout worker that threw "window is
// not defined", the worker died, and Tidy up fell back to setting every step
// in one line 280px apart. On the page it was undefined, so laying out a flow
// on a phone threw. Only @dagrejs/dagre, which ships ESM, may be imported.
describe('dagre import', () => {
  it('nothing imports the dagre 0.8 package', () => {
    const files = import.meta.glob('/src/**/*.{ts,tsx}', { query: '?raw', import: 'default', eager: true }) as Record<string, string>
    const offenders = Object.entries(files)
      .filter(([, src]) => /from\s+['"]dagre['"]|require\(['"]dagre['"]\)/.test(src))
      .map(([f]) => f)
    expect(offenders).toEqual([])
  })
})
