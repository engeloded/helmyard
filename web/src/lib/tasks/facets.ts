import type { Task, TaskBoard } from '@/api/tasks'
import { isClosed } from './groups'
import { choicesOf } from './fields'
import { chainOf, holdersOf, isBlocked, isHolder, partsOf, type Relations } from './relations'
import type { TasksSearch } from './search'

export interface FacetValue {
  value: string
  label: string
  /** How many of the listed tickets have it. */
  count: number
}

/** Something that the tickets of a board can be told apart by. */
export interface Facet {
  id: string
  name: string
  values: FacetValue[]
}

const PREFIX = /^([^\s:]+):./
const prefixOf = (label: string) => PREFIX.exec(label)?.[1]
const capital = (word: string) => word.charAt(0).toUpperCase() + word.slice(1).replace(/_/g, ' ')

/** What a ticket has of a facet. Labels with a prefix, such as `area:web`, are facets of their own. */
export function valuesIn(task: Task, facet: string): string[] {
  const one = (value?: string) => (value ? [value] : [])
  switch (facet) {
    case 'status':
      return one(task.status)
    case 'type':
      return one(task.type)
    case 'priority':
      return one(task.priority?.name)
    case 'people':
      return task.people
    case 'parent':
      return one(task.parent)
    case 'labels':
      return task.labels.filter((label) => !prefixOf(label))
  }
  if (facet.startsWith('labels:')) return task.labels.filter((label) => prefixOf(label) === facet.slice('labels:'.length))
  return task.extra?.[facet] ?? []
}

const WORK: Record<string, { label: (board: TaskBoard) => string; has: (task: Task, relations: Relations) => boolean }> = {
  ready: {
    label: () => 'Ready to start',
    has: (task, relations) => task.state === 'todo' && task.session_ids.length === 0 && !isBlocked(task) && !isHolder(relations, task),
  },
  blocked: { label: () => 'Blocked', has: isBlocked },
  session: { label: () => 'Has a session', has: (task) => task.session_ids.length > 0 },
  loose: { label: (board) => `In no ${board.parent.toLowerCase()}`, has: (task, relations) => !task.parent && !isHolder(relations, task) },
}

/** The values that the tickets have: in the board's order where it has one, else the most used first. */
function used(tasks: Task[], id: string, order: string[] = [], label = (value: string) => value): FacetValue[] {
  const counts = new Map<string, number>()
  for (const task of tasks) for (const value of new Set(valuesIn(task, id))) counts.set(value, (counts.get(value) ?? 0) + 1)
  const place = (value: string) => (order.includes(value) ? order.indexOf(value) : order.length)
  return [...counts]
    .map(([value, count]) => ({ value, label: label(value), count }))
    .sort((a, b) => place(a.value) - place(b.value) || b.count - a.count || a.label.localeCompare(b.label))
}

function priorities(tasks: Task[]): string[] {
  const ranks = new Map(tasks.flatMap(({ priority }) => (priority ? [[priority.name, priority.rank] as const] : [])))
  return [...ranks].sort((a, b) => a[1] - b[1]).map(([name]) => name)
}

/** All that the tickets of a list can be filtered by. What none of them has is left out. */
export function facetsOf(board: TaskBoard, tasks: Task[], relations: Relations): Facet[] {
  const nameOf = (id: string, other: string) => board.fields.find((field) => field.id === id)?.name ?? other
  // The facets are of what is shown, so the order goes by the labels.
  const orderOf = (id: string) => {
    const field = board.fields.find((one) => one.id === id)
    return field && choicesOf(field).map(({ label }) => label)
  }
  const plain = (id: string, name: string, order = orderOf(id)): Facet => ({ id, name: nameOf(id, name), values: used(tasks, id, order) })

  const work = Object.entries(WORK).map(([value, { label, has }]) => ({ value, label: label(board), count: tasks.filter((task) => has(task, relations)).length }))
  const statuses = used(tasks, 'status', board.statuses.map(({ name }) => name))
  // Closed ones are listed only once somebody asks for them.
  const unlisted = board.can.closed ? board.statuses.filter(({ name, state }) => isClosed(state) && statuses.every(({ value }) => value !== name)) : []
  const holders = tasks.filter((task) => isHolder(relations, task)).map((task) => ({ value: task.key, label: task.title || task.key, count: partsOf(relations, task.key).length }))
  // What holds a ticket need not be in the list: then only its key is known.
  const away = [...new Set(tasks.flatMap(({ parent }) => (parent && !relations.known.has(parent) ? [parent] : [])))].map((key) => ({ value: key, label: key, count: partsOf(relations, key).length }))
  const extra = [...new Set([...board.fields.map(({ id }) => id), ...tasks.flatMap((task) => Object.keys(task.extra ?? {}))])].filter((id) => tasks.some((task) => task.extra?.[id]))
  const prefixes = [...new Set(tasks.flatMap((task) => task.labels.map(prefixOf).filter((prefix) => prefix !== undefined)))].sort()
  const facets: Facet[] = [
    { id: 'is', name: 'Work', values: work.filter(({ count }) => count > 0) },
    { id: 'status', name: nameOf('status', 'Status'), values: [...statuses, ...unlisted.map(({ name }) => ({ value: name, label: name, count: 0 }))] },
    plain('type', 'Type'),
    plain('priority', 'Priority', priorities(tasks)),
    { id: 'parent', name: board.parent, values: [...holders, ...away].sort((a, b) => b.count - a.count || a.label.localeCompare(b.label)) },
    ...extra.map((id) => plain(id, capital(id))),
    plain('people', 'Assignees'),
    plain('labels', 'Labels', []),
    ...prefixes.map((prefix) => ({ id: `labels:${prefix}`, name: capital(prefix), values: used(tasks, `labels:${prefix}`, [], (value) => value.slice(prefix.length + 1)) })),
  ]
  return facets.filter(({ values }) => values.length > 0)
}

/** What the rows can be grouped by, beside the state. */
export const groupings = (facets: Facet[]) => facets.filter(({ id }) => id !== 'is')

/** Whether a ticket has one of the chosen values of every facet, as the address says it. */
export function chosenBy({ where = {}, every }: TasksSearch, relations: Relations): (task: Task) => boolean {
  const tests = Object.entries(where).map(([facet, wanted]): ((task: Task) => boolean) => {
    if (facet === 'is') return (task) => wanted.some((value) => Object.hasOwn(WORK, value) && WORK[value].has(task, relations))
    if (facet === 'parent') return (task) => wanted.includes(task.key) || holdersOf(relations, task).some((key) => wanted.includes(key))
    if (facet === 'chain') {
      const chains = wanted.map((key) => chainOf(relations, key))
      return (task) => chains.some((chain) => chain.has(task.key))
    }
    if (every && facet === 'labels') return (task) => wanted.every((value) => task.labels.includes(value))
    return (task) => valuesIn(task, facet).some((value) => wanted.includes(value))
  })
  return (task) => tests.every((test) => test(task))
}

/** What a chosen value is called, also one that no listed ticket has. */
export function wordsFor(facets: Facet[], id: string, value: string): string {
  const facet = facets.find((one) => one.id === id)
  const label = facet?.values.find((one) => one.value === value)?.label ?? value
  if (id === 'is') return label
  return `${id === 'chain' ? 'Chain of' : `${facet?.name ?? capital(id)}:`} ${label}`
}

/** Whether the address asks for tickets that are closed. */
export const asksForClosed = (board: TaskBoard, { closed, where }: TasksSearch) =>
  board.can.closed && (closed || board.statuses.some(({ name, state }) => isClosed(state) && where?.status?.includes(name)))
