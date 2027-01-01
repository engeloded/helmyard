export const GROUPINGS = ['state', 'epic', 'priority'] as const
export type Grouping = (typeof GROUPINGS)[number]

/** What the Tasks page keeps in its address. What is left out has its default. */
export interface TasksSearch {
  board?: string
  /** The open ticket. */
  ticket?: string
  /** Asked of the source, in all texts. */
  q?: string
  /** The words that the rows are filtered by. */
  filter?: string
  group?: Exclude<Grouping, 'state'>
  view?: 'columns'
  closed?: true
}

const MAX = 300
const text = (value: unknown) => (typeof value === 'string' || typeof value === 'number' ? String(value).trim().slice(0, MAX) : '')

/** parseTasksSearch keeps what is valid in an address and drops the rest. */
export function parseTasksSearch(raw: Record<string, unknown>): TasksSearch {
  const [board, ticket, q, filter] = [text(raw.board), text(raw.ticket), text(raw.q), text(raw.filter)]
  return {
    ...(board && { board }),
    ...(ticket && { ticket }),
    ...(q && { q }),
    ...(filter && { filter }),
    ...((raw.group === 'epic' || raw.group === 'priority') && { group: raw.group }),
    ...(raw.view === 'columns' && { view: 'columns' as const }),
    ...((raw.closed === true || raw.closed === 'true') && { closed: true as const }),
  }
}
