import type { Task, TaskBoard, TaskChange, TaskDetail, TaskField, TaskRef } from '@/api/tasks'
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

/** The changes that a bulk edit makes. A ticket that has it already needs none. */
export function bulkChanges(tasks: Task[], field: TaskField, how: 'set' | 'add' | 'remove', value: string): TaskChange[] {
  if (!isListed(field)) return tasks.filter((task) => task.seen?.[field.id] !== undefined || shownValue(task, field.id) !== value).map((task) => setTo(task, field.id, value))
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
 *  One that is not shown as it is cannot be added by what is shown. */
export function offersOf(board: TaskBoard, field: string, tasks: Task[], how: 'add' | 'remove' = 'add'): string[] {
  const known = how === 'add' ? (board.fields.find((f) => f.id === field)?.values ?? []) : []
  const used = tasks.flatMap((task) => shownValues(task, field).filter(({ entry, label }) => how === 'remove' || entry === label)).map(({ label }) => label)
  return [...new Set([...known, ...used.sort((a, b) => a.localeCompare(b))])]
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
