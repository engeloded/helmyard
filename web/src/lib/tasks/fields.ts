import type { Task, TaskBoard, TaskChange, TaskDetail, TaskField } from '@/api/tasks'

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
      return task.type ?? ''
    case 'priority':
      return task.priority?.name ?? ''
    case 'text':
      return 'text' in task ? task.text : ''
  }
  return task.extra?.[field]?.join(', ') ?? ''
}

export function shownValues(task: Task | TaskDetail, field: string): { entry: string; label: string }[] {
  if (field === 'depends_on') return 'depends_on' in task ? task.depends_on.map((ref) => ({ entry: ref.entry ?? ref.key, label: ref.key || (ref.entry ?? '') })) : []
  const values = field === 'labels' ? task.labels : field === 'people' ? task.people : (task.extra?.[field] ?? [])
  return values.map((value) => ({ entry: value, label: value }))
}

/** A change of a field with one value, from what the user sees. */
export const setTo = (task: Task | TaskDetail, field: string, to: string): TaskChange => ({
  key: task.key, field, from: task.seen?.[field] ?? shownValue(task, field), to,
})

/** The changes that a bulk edit makes. A ticket that has it already needs none. */
export function bulkChanges(tasks: Task[], field: TaskField, how: 'set' | 'add' | 'remove', value: string): TaskChange[] {
  if (!isListed(field)) return tasks.filter((task) => shownValue(task, field.id) !== value).map((task) => setTo(task, field.id, value))
  const has = (task: Task) => shownValues(task, field.id).some(({ entry }) => entry === value)
  return tasks.filter((task) => has(task) === (how === 'remove')).map((task) => ({ key: task.key, field: field.id, [how]: value }))
}

/** What the user can choose from: the values that the board knows, and those that its tickets have. */
export function offersOf(board: TaskBoard, field: string, tasks: Task[]): string[] {
  const known = board.fields.find((f) => f.id === field)?.values ?? []
  const used = field === 'labels' || field === 'people' ? tasks.flatMap((task) => (field === 'labels' ? task.labels : task.people)) : tasks.flatMap((task) => task.extra?.[field] ?? [])
  return [...new Set([...known, ...used.sort((a, b) => a.localeCompare(b))])]
}
