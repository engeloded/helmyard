// How the panes of one tab share its place: a tree of splits, whose leaves are the ids of the panes.
// Nothing here changes what it is given.

export type Side = 'left' | 'right' | 'up' | 'down'

export interface Split {
  /** Side by side, or one above the other. */
  dir: 'row' | 'col'
  /** The part of the first. */
  ratio: number
  a: Tree
  b: Tree
}
export type Tree = number | Split

/** The way to a split from the root, such as 'ab': the second half of the first half. */
export type Path = string

/** A place in percent of the tab's own. */
export interface Box {
  x: number
  y: number
  w: number
  h: number
}
export interface PaneBox extends Box {
  id: number
}
/** The line between the halves of a split. The box is that of the whole split. */
export interface Divider extends Box {
  path: Path
  dir: Split['dir']
  ratio: number
}

/** Neither half gets smaller than this part. */
export const LEAST_RATIO = 0.15
const HALF = 0.5
const WHOLE: Box = { x: 0, y: 0, w: 100, h: 100 }

export const clampRatio = (ratio: number) => Math.min(1 - LEAST_RATIO, Math.max(LEAST_RATIO, ratio))

export const leavesOf = (tree: Tree): number[] => (typeof tree === 'number' ? [tree] : [...leavesOf(tree.a), ...leavesOf(tree.b)])

export function replaceLeaf(tree: Tree, id: number, by: Tree): Tree {
  if (typeof tree === 'number') return tree === id ? by : tree
  return { ...tree, a: replaceLeaf(tree.a, id, by), b: replaceLeaf(tree.b, id, by) }
}

/** The tree without a pane, whose place goes to the other half. Null when nothing is left. */
export function withoutLeaf(tree: Tree, id: number): Tree | null {
  if (typeof tree === 'number') return tree === id ? null : tree
  const a = withoutLeaf(tree.a, id)
  const b = withoutLeaf(tree.b, id)
  if (a === null) return b
  return b === null ? a : { ...tree, a, b }
}

/** Splits the place of the pane `at` in halves, and puts a pane or a whole tree on that side of it. */
export function splitLeaf(tree: Tree, at: number, by: Tree, side: Side): Tree {
  const isFirst = side === 'left' || side === 'up'
  return replaceLeaf(tree, at, { dir: side === 'left' || side === 'right' ? 'row' : 'col', ratio: HALF, a: isFirst ? by : at, b: isFirst ? at : by })
}

/** Moves the line of the split at `path`. */
export function withRatio(tree: Tree, path: Path, ratio: number): Tree {
  if (typeof tree === 'number') return tree
  if (path === '') return { ...tree, ratio: clampRatio(ratio) }
  const half = path[0] === 'a' ? 'a' : 'b'
  return { ...tree, [half]: withRatio(tree[half], path.slice(1), ratio) }
}

/** Where every pane is, and every line between them. */
export function layOut(tree: Tree, box: Box = WHOLE, path: Path = ''): { panes: PaneBox[]; dividers: Divider[] } {
  if (typeof tree === 'number') return { panes: [{ id: tree, ...box }], dividers: [] }
  const { dir, ratio } = tree
  const isRow = dir === 'row'
  const cut = (isRow ? box.w : box.h) * ratio
  const a = layOut(tree.a, isRow ? { ...box, w: cut } : { ...box, h: cut }, `${path}a`)
  const b = layOut(tree.b, isRow ? { ...box, x: box.x + cut, w: box.w - cut } : { ...box, y: box.y + cut, h: box.h - cut }, `${path}b`)
  return { panes: [...a.panes, ...b.panes], dividers: [{ ...box, path, dir, ratio }, ...a.dividers, ...b.dividers] }
}

const STEPS: Record<Side, [number, number]> = { left: [-1, 0], right: [1, 0], up: [0, -1], down: [0, 1] }

/** The pane on that side of a pane: the nearest one, and of those the most level with it. */
export function neighbourOf(tree: Tree, id: number, side: Side): number | undefined {
  const { panes } = layOut(tree)
  const from = panes.find((pane) => pane.id === id)
  if (!from) return undefined
  const [dx, dy] = STEPS[side]
  const middle = ({ x, y, w, h }: Box) => [x + w / 2, y + h / 2]
  const [x, y] = middle(from)
  const away = panes.flatMap((pane) => {
    const [px, py] = middle(pane)
    const ahead = (px - x) * dx + (py - y) * dy
    const aside = Math.abs((px - x) * dy + (py - y) * dx)
    return ahead > 1 ? [{ id: pane.id, far: ahead + aside * 2 }] : []
  })
  return away.sort((a, b) => a.far - b.far)[0]?.id
}
