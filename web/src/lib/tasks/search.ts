export const VIEWS = ['list', 'tree', 'order', 'columns'] as const
export type View = (typeof VIEWS)[number]

export const SORTS = ['urgent', 'awaited', 'changed', 'newest', 'oldest', 'small', 'number'] as const
export type Sort = (typeof SORTS)[number]

/** By facet, the values of which a ticket has to have one. */
export type Where = Record<string, string[]>

/** What the Tasks page keeps in its address. What is left out has its default. */
export interface TasksSearch {
  project?: string
  board?: string
  /** The open ticket. */
  ticket?: string
  /** Asked of the source, in all texts. */
  q?: string
  /** The words that the rows are filtered by. */
  filter?: string
  where?: Where
  /** A ticket has to have every chosen label, not only one of them. */
  every?: true
  /** The id of the facet that makes the groups, or `none`. Without it the state does. */
  group?: string
  sort?: Exclude<Sort, 'urgent'>
  view?: Exclude<View, 'list'>
  closed?: true
}

const MAX = 300
const MAX_VALUES = 60
const text = (value: unknown) => (typeof value === 'string' || typeof value === 'number' ? String(value).trim().slice(0, MAX) : '')
const isOn = (value: unknown) => value === true || value === 'true'
/** The value if it is one of those that the address can have: not the first, which is the default. */
const oneOf = <T extends string>(value: unknown, [, ...all]: readonly T[]) => all.find((one) => one === value)

function parseWhere(raw: unknown): Where | undefined {
  if (typeof raw !== 'object' || raw === null || Array.isArray(raw)) return undefined
  const facets = Object.entries(raw).flatMap(([id, values]): [string, string[]][] => {
    const wanted = Array.isArray(values) ? [...new Set(values.map(text).filter(Boolean))].slice(0, MAX_VALUES) : []
    return wanted.length > 0 ? [[id, wanted]] : []
  })
  return facets.length > 0 ? Object.fromEntries(facets.slice(0, MAX_VALUES)) : undefined
}

/** parseTasksSearch keeps what is valid in an address and drops the rest. */
export function parseTasksSearch(raw: Record<string, unknown>): TasksSearch {
  const [project, board, ticket, q, filter, group] = [text(raw.project), text(raw.board), text(raw.ticket), text(raw.q), text(raw.filter), text(raw.group)]
  const [where, sort, view] = [parseWhere(raw.where), oneOf(raw.sort, SORTS), oneOf(raw.view, VIEWS)]
  return {
    ...(project && { project }),
    ...(board && { board }),
    ...(ticket && { ticket }),
    ...(q && { q }),
    ...(filter && { filter }),
    ...(where && { where }),
    ...(isOn(raw.every) && { every: true as const }),
    ...(group && group !== 'state' && { group }),
    ...(sort && { sort: sort as TasksSearch['sort'] }),
    ...(view && { view: view as TasksSearch['view'] }),
    ...(isOn(raw.closed) && { closed: true as const }),
  }
}

/** The same address with a value of a facet put in, or taken out if it is there. */
export function toggled(search: TasksSearch, facet: string, value: string): TasksSearch {
  const there = search.where?.[facet] ?? []
  const next = there.includes(value) ? there.filter((one) => one !== value) : [...there, value]
  // To have all of one label is to have that label.
  const every = facet === 'labels' && next.length < 2 ? undefined : search.every
  return { ...search, every, where: { ...search.where, [facet]: next } }
}
