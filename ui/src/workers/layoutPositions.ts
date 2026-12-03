import dagre from '@dagrejs/dagre';

/** The size a step is laid out at when it has not been drawn yet. */
const DEFAULT_WIDTH = 250;
const DEFAULT_HEIGHT = 100;

/**
 * Room between steps. Between two columns sits a line with its rate label and
 * the add buttons on both cards' handles, which dagre's default 50px squashed.
 */
const SPACING = { ranksep: 110, nodesep: 48, edgesep: 24 };

/** A flow wider than this many times its height is wrapped into rows. */
const MAX_ASPECT = 3;
/** A flow narrower than this, about ten steps, fits a screen and stays on one row. */
const MIN_WRAP_WIDTH = 4000;
/** The shape a wrapped flow aims for: a little wider than tall, like a screen. */
const TARGET_ASPECT = 2;
/** Space between two rows of a wrapped flow, for the line that joins them. */
const ROW_GAP = 140;

export type LayoutRequest = {
  id: number;
  direction: 'LR' | 'TB' | 'RL' | 'BT';
  /** Each step at the size it was drawn, when known, so a tall step keeps its neighbours off it. */
  nodes: { id: string; width?: number; height?: number }[];
  edges: { source: string; target: string }[];
};

export type LayoutResponse = {
  id: number;
  /** Top-left corners, which is how React Flow positions a node. */
  nodes: { id: string; x: number; y: number }[];
};

/** Lays the steps out with dagre. Kept apart from the worker so it can be tested. */
export function layoutPositions({ id, direction, nodes, edges }: LayoutRequest): LayoutResponse {
  const g = new dagre.graphlib.Graph();
  g.setDefaultEdgeLabel(() => ({}));
  g.setGraph({ rankdir: direction, ...SPACING });

  const size = (n: LayoutRequest['nodes'][number]) => ({
    width: n.width || DEFAULT_WIDTH,
    height: n.height || DEFAULT_HEIGHT,
  });
  for (const n of nodes) g.setNode(n.id, size(n));
  for (const e of edges) g.setEdge(e.source, e.target);

  dagre.layout(g);

  const placed: Placed[] = nodes.map((n) => {
    const pos = g.node(n.id);
    const { width, height } = size(n);
    return { id: n.id, x: (pos?.x ?? 0) - width / 2, y: (pos?.y ?? 0) - height / 2, w: width, h: height };
  });

  return {
    id,
    nodes: (direction === 'LR' ? wrapIntoRows(placed) : placed).map(({ id: nid, x, y }) => ({ id: nid, x, y })),
  };
}

type Placed = { id: string; x: number; y: number; w: number; h: number };
type Column = { members: Placed[]; left: number; right: number };

/**
 * Wraps a flow laid out left to right into rows, like lines of text, when it
 * is far wider than it is tall. A long chain of steps is one card tall and
 * tens of thousands of pixels wide; at any zoom where a card can be read only
 * a sliver of it fits on screen. Rows are cut between dagre's columns, so a
 * branch's lanes stay side by side within a row, and preferably where a column
 * holds a single step, so no branch is cut in two.
 */
function wrapIntoRows(placed: Placed[]): Placed[] {
  if (placed.length < 2) return placed;
  const columns = columnsOf(placed);
  const left = columns[0].left;
  const width = columns[columns.length - 1].right - left;
  const top = Math.min(...placed.map((p) => p.y));
  const height = Math.max(...placed.map((p) => p.y + p.h)) - top;
  if (width <= MIN_WRAP_WIDTH || width <= height * MAX_ASPECT) return placed;

  const rows = Math.min(columns.length, Math.max(2, Math.round(Math.sqrt(width / (height * TARGET_ASPECT)))));
  const out: Placed[] = [];
  let cursorY = top;
  for (const band of cutIntoBands(columns, width / rows)) {
    const members = band.flatMap((c) => c.members);
    const bandTop = Math.min(...members.map((p) => p.y));
    const bandBottom = Math.max(...members.map((p) => p.y + p.h));
    const dx = left - band[0].left;
    const dy = cursorY - bandTop;
    for (const p of members) out.push({ ...p, x: p.x + dx, y: p.y + dy });
    cursorY += bandBottom - bandTop + ROW_GAP;
  }
  return out;
}

/** dagre's columns, left to right: in a left-to-right layout a rank shares one centre. */
function columnsOf(placed: Placed[]): Column[] {
  const byCentre = new Map<number, Placed[]>();
  for (const p of placed) {
    const centre = Math.round(p.x + p.w / 2);
    byCentre.set(centre, [...(byCentre.get(centre) ?? []), p]);
  }
  return [...byCentre.entries()]
    .sort(([a], [b]) => a - b)
    .map(([, members]) => ({
      members,
      left: Math.min(...members.map((p) => p.x)),
      right: Math.max(...members.map((p) => p.x + p.w)),
    }));
}

/**
 * Groups columns into rows about `ideal` wide. Each row ends at the column
 * that fits; the next row starts, among the last few columns that fit, at the
 * one with the fewest steps, the latest on a tie.
 */
function cutIntoBands(columns: Column[], ideal: number): Column[][] {
  const bands: Column[][] = [];
  let start = 0;
  while (start < columns.length) {
    const bandLeft = columns[start].left;
    let end = start;
    while (end + 1 < columns.length && columns[end + 1].right - bandLeft <= ideal) end++;
    if (end + 1 >= columns.length) {
      bands.push(columns.slice(start));
      break;
    }
    const earliest = Math.max(start + 1, Math.ceil(start + 0.6 * (end + 1 - start)));
    let next = end + 1;
    for (let s = end; s >= earliest; s--) {
      if (columns[s].members.length < columns[next].members.length) next = s;
    }
    bands.push(columns.slice(start, next));
    start = next;
  }
  return bands;
}
