// The sessions of a group as a tree: each directly followed by those that it started.

/** The live session right above one. A server of an older version names only the outermost. */
export const underOf = ({ under, helper_of }: { under?: string; helper_of?: string }) => under ?? helper_of

interface Above {
  id: string
  under?: string
  helper_of?: string
}

/** The live sessions above one, the nearest first, as far as all the live ones tell. Where one is not
 *  among them, as one of a remote server that was left out, the outermost goes on. */
export function startersOf<T extends Above>(session: T, byId: ReadonlyMap<string, T>): T[] {
  const starters: T[] = []
  const seen = new Set([session.id])
  let one = session
  for (;;) {
    const next = byId.get(underOf(one) ?? '') ?? byId.get(one.helper_of ?? '')
    if (!next || seen.has(next.id)) return starters
    seen.add(next.id)
    starters.push(next)
    one = next
  }
}

/** The order in which sessions started. */
export const byCreation = (a: { id: string; created_at: string }, b: { id: string; created_at: string }) =>
  Date.parse(a.created_at) - Date.parse(b.created_at) || a.id.localeCompare(b.id)

/** Where a session stands in its tree. */
export interface Place<T> {
  item: T
  /** How far below the top it is. A lead has 0, its direct ones 1, and so have those that stand by themselves. */
  depth: number
  /** Those above it, the outermost first. */
  above: T[]
}

interface Tree<T> {
  ref: (item: T) => string
  /** The refs of those above, the nearest first. It hangs under the first that is a member. */
  above: (item: T) => readonly string[]
  /** The order of those below one session. */
  compare: (a: T, b: T) => number
  /** The session at the top of the whole group. */
  lead?: T
  /** Whether those that hang under nobody stand under the lead. */
  gathers?: boolean
}

/** Every member once, depth first. Those at the top keep the order in which they came. */
export function sessionTree<T>(members: readonly T[], { ref, above: startersIn, compare, lead, gathers }: Tree<T>): Place<T>[] {
  const byRef = new Map(members.map((item) => [ref(item), item]))
  const parentOf = (item: T): T | undefined => {
    if (item === lead) return undefined
    const nearest = startersIn(item).find((one) => byRef.has(one))
    const parent = byRef.get(nearest ?? '')
    return parent ?? (gathers ? lead : undefined)
  }
  const below = new Map<T, T[]>()
  for (const item of [...members].sort(compare)) {
    const parent = parentOf(item)
    if (parent) below.set(parent, [...(below.get(parent) ?? []), item])
  }
  const places: Place<T>[] = []
  const seen = new Set<T>()
  const visit = (item: T, depth: number, above: T[]) => {
    if (seen.has(item)) return
    seen.add(item)
    places.push({ item, depth, above })
    for (const next of below.get(item) ?? []) visit(next, depth + 1, [...above, item])
  }
  const top = (item: T) => (item === lead ? visit(item, 0, []) : visit(item, 1, []))
  for (const item of members) if (!parentOf(item)) top(item)
  // What is left started each other in a circle, or hangs under one. The circle is entered at one of its own.
  for (const item of [...members].sort(compare)) {
    if (seen.has(item)) continue
    const way = new Set<T>()
    let one = item
    while (!way.has(one)) {
      way.add(one)
      one = parentOf(one)!
    }
    if (gathers && lead) visit(one, 1, [lead])
    else top(one)
  }
  return places
}
