import type { Task, TaskBoard, TaskChange, TaskDetail, TaskField, TaskOption, TaskRef } from '@/api/tasks'
import type { Typed } from './origins'

/** What is filled in for a new ticket, as it is put aside. */
export const typedIn = (draft: Record<string, string[]>): Typed[] => Object.entries(draft).map(([field, values]) => ({ label: `New ticket, ${field}`, text: values.join(', ') }))

/** How many tickets one request can change. */
export const MAX_CHANGES = 100

export const isListed = (field: TaskField) => field.kind === 'list' || field.kind === 'tickets'

/** What a ticket shows in a field that has one value. */
export function shownValue(task: Task | TaskDetail, field: string): string {
  switch (field) {
    case 'title':
    case 'status':
      return task[field]
    case 'type':
    case 'parent':
      return task[field] ?? ''
    case 'priority':
      return task.priority?.name ?? ''
    case 'text':
      return 'text' in task ? task.text : ''
  }
  return task.extra?.[field]?.join(', ') ?? ''
}

// Where a field has options, the user reads the label and the source takes the value. Without them
// a value is both.

// A source can declare a kind of field that the page has no way to write. Such a field is only shown.
const EDITED = new Set<string>(['choice', 'line', 'text', 'list', 'tickets'])
export const isEdited = (field: TaskField) => EDITED.has(field.kind)

/** What can be chosen in a field. */
export const choicesOf = (field: TaskField): TaskOption[] => field.options ?? field.values.map((value) => ({ value, label: value }))

/** What the source takes for the words that somebody picked or typed: the value of the option with
 *  that label, if one alone has it. Otherwise the words go as they are, and the source says what is wrong. */
export const valueOf = (field: TaskField | undefined, label: string) => {
  const meant = field?.options?.filter((one) => one.label === label) ?? []
  return meant.length === 1 ? meant[0].value : label
}

export const labelOf = (field: TaskField | undefined, value: string) => field?.options?.find((one) => one.value === value)?.label ?? value

/** The value of the choice that a ticket has now: the one that `seen` names, or without it the one
 *  that is shown. Undefined where none is it. */
export const markedIn = (choices: TaskOption[], seen: string | undefined, shown: string): string | undefined =>
  (seen !== undefined ? choices.find((one) => one.value === seen) : (choices.find((one) => one.value === shown) ?? choices.find((one) => one.label === shown)))?.value

/** The type that holds tickets and that a new one can be. Without types it is the board's word for it. */
export function holderType(board: TaskBoard): TaskOption | undefined {
  const field = board.fields.find((one) => one.id === 'type' && one.new)
  if (!field) return undefined
  const choices = choicesOf(field)
  if (!board.types?.length) return choices.find((one) => one.label === board.parent)
  const holding = choices.filter((choice) => board.types!.some((type) => type.level === 1 && (type.id || type.name) === choice.value))
  return holding.find((one) => one.label === board.parent) ?? holding[0]
}

/** The tickets that a field of one ticket names. A row of the list has none. */
export function refsOf(task: Task | TaskDetail, field: string): TaskRef[] {
  if (field === 'depends_on' && 'depends_on' in task) return task.depends_on
  if (field === 'members' && 'members' in task) return task.members
  return []
}

/** The entries of a field: what is shown, and what a change gives to remove it. */
export function shownValues(task: Task | TaskDetail, field: string): { entry: string; label: string }[] {
  if (field === 'depends_on' || field === 'members') return refsOf(task, field).map((ref) => ({ entry: ref.entry ?? ref.key, label: ref.key || (ref.entry ?? '') }))
  const values = field === 'labels' ? task.labels : field === 'people' ? task.people : (task.extra?.[field] ?? [])
  return values.map((value) => ({ entry: task.names?.[field]?.[value] ?? value, label: value }))
}

/** A change of a field with one value, from what the user sees. */
export const setTo = (task: Task | TaskDetail, field: string, to: string): TaskChange => ({
  key: task.key, field, from: task.seen?.[field] ?? shownValue(task, field), to,
})

/** What an editor of a field begins with. */
export const editedValue = (task: TaskDetail, field: string): string => task.exact?.[field] ?? shownValue(task, field)

/** Whether the list already knows that the ticket cannot go to the status. */
export const isBarred = (task: Task, field: string, value: string) => field === 'status' && task.can_go !== undefined && !task.can_go.includes(value)

/** Whether the ticket has the value for sure. One that is not shown as it is can only be told by
 *  the option that it names. */
const isThere = (task: Task, field: TaskField, value: string) =>
  field.options
    ? markedIn(field.options, task.seen?.[field.id], shownValue(task, field.id)) === value
    : task.seen?.[field.id] === undefined && shownValue(task, field.id) === value

/** The changes that a bulk edit makes. A ticket that has it already needs none. */
export function bulkChanges(tasks: Task[], field: TaskField, how: 'set' | 'add' | 'remove', value: string): TaskChange[] {
  if (!isListed(field)) return tasks.filter((task) => !isThere(task, field, value)).map((task) => setTo(task, field.id, value))
  if (how !== 'remove') return tasks.filter((task) => shownValues(task, field.id).every(({ entry }) => entry !== value)).map((task) => ({ key: task.key, field: field.id, add: value }))
  const [exact = value, ...others] = meantBy(tasks, field, value)
  if (others.length > 0) return []
  return tasks.flatMap((task) =>
    // Among the entries that are not shown only the source can look.
    task.more?.includes(field.id) || shownValues(task, field.id).some(({ entry }) => entry === exact) ? [{ key: task.key, field: field.id, remove: exact }] : [],
  )
}

/** The entries that a shown value can stand for. With more than one nobody can tell which is meant. */
export const meantBy = (tasks: Task[], field: TaskField, value: string): string[] => [
  ...new Set(tasks.flatMap((task) => shownValues(task, field.id).filter(({ entry, label }) => label === value || entry === value).map(({ entry }) => entry))),
]

/** What the user can choose from: the values that the board knows, and those that its tickets have.
 *  One that is not shown as it is cannot be added by what is shown. Two options of one name are told
 *  apart by their values. */
export function offersOf(board: TaskBoard, field: string, tasks: Task[], how: 'add' | 'remove' = 'add'): Offer[] {
  const of = board.fields.find((f) => f.id === field)
  const choices = how === 'add' && of ? choicesOf(of) : []
  const known = new Set(choices.map(({ label }) => label))
  const twice = new Set(choices.filter(({ label }, at) => choices.findIndex((one) => one.label === label) !== at).map(({ label }) => label))
  const used = tasks.flatMap((task) => shownValues(task, field).filter(({ entry, label }) => how === 'remove' || entry === label)).map(({ label }) => label)
  return [
    ...(of?.options ? choices.map((one) => (twice.has(one.label) ? one : one.label)) : known),
    ...[...new Set(used)].filter((label) => !known.has(label)).sort((a, b) => a.localeCompare(b)),
  ]
}

/** Something to choose, with words that help to find it. */
export type Offer = string | { value: string; label: string }

/** What the user can choose from for one ticket or a new one. Where a field names tickets, these are
 *  the listed ones, found by their titles too, without the ticket itself. */
export const offersFor = (board: TaskBoard, field: TaskField, tasks: Task[], self?: string): Offer[] =>
  field.kind === 'tickets' || field.id === 'parent'
    ? tasks.filter((task) => task.key !== self).map((task) => ({ value: task.key, label: task.title }))
    : offersOf(board, field.id, tasks)

/** What is said of a new ticket that has no key: nothing can be opened, linked or moved into it. */
export const NOT_HERE = 'The ticket is created, but it is not on this board.'
