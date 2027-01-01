import type { Task, TaskState } from '@/api/tasks'
import type { Grouping } from './search'

export const STATES: { state: TaskState; name: string }[] = [
  { state: 'doing', name: 'In progress' },
  { state: 'todo', name: 'To do' },
  { state: 'later', name: 'Later' },
  { state: 'done', name: 'Done' },
  { state: 'dropped', name: 'Dropped' },
]

export const isClosed = (state: TaskState | undefined) => state === 'done' || state === 'dropped'

export interface TaskGroup {
  id: string
  title: string
  /** The epic itself, where the list has it. */
  epic?: Task
  items: Task[]
}

/** The most urgent first, then what changed last. */
function inOrder(a: Task, b: Task): number {
  const rank = (task: Task) => task.priority?.rank ?? Number.MAX_SAFE_INTEGER
  return rank(a) - rank(b) || (b.updated ?? '').localeCompare(a.updated ?? '') || a.key.localeCompare(b.key, undefined, { numeric: true })
}

/** Whether every word is somewhere in what the row shows. */
export function matches(task: Task, words: string): boolean {
  const said = [task.key, task.title, task.type, task.status, task.priority?.name, ...task.labels, ...task.people].join('\n').toLowerCase()
  return words.toLowerCase().split(/\s+/).every((word) => said.includes(word))
}

const stateGroups = (items: Task[]): TaskGroup[] => STATES.map(({ state, name }) => ({ id: state, title: name, items: items.filter((t) => t.state === state) }))

function priorityGroups(items: Task[]): TaskGroup[] {
  const groups = new Map<string, TaskGroup>()
  for (const task of items) {
    const name = task.priority?.name ?? ''
    const group = groups.get(name) ?? { id: `priority ${name}`, title: name || 'No priority', items: [] }
    group.items.push(task)
    groups.set(name, group)
  }
  return [...groups.values()]
}

/** An epic stands above its tickets, also above those that the filter leaves of it. */
function epicGroups(items: Task[], all: Task[]): TaskGroup[] {
  const known = new Map(all.map((task) => [task.key, task]))
  const groups = new Map<string, TaskGroup>()
  const none: TaskGroup = { id: 'epic', title: 'No epic', items: [] }
  // A subtask belongs where its story does. Only an epic heads a group, so no ticket is there twice.
  const holderOf = (task: Task) => {
    let key = task.parent
    for (let up = key && known.get(key), steps = 0; up && !up.is_epic && steps < 10; up = key && known.get(key), steps++) key = up.parent
    return key
  }
  const groupOf = (key: string) => {
    const epic = known.get(key)
    const group = groups.get(key) ?? { id: `epic ${key}`, title: epic?.title ?? key, epic, items: [] }
    groups.set(key, group)
    return group
  }
  for (const task of items) {
    if (task.is_epic) groupOf(task.key)
    else {
      const holder = holderOf(task)
      ;(holder ? groupOf(holder) : none).items.push(task)
    }
  }
  return [...groups.values(), none]
}

/** The tickets that the filter leaves, in groups that are not empty. */
export function groupTasks(all: Task[], words: string, by: Grouping): TaskGroup[] {
  const wanted = words.trim()
  const items = (wanted ? all.filter((task) => matches(task, wanted)) : [...all]).sort(inOrder)
  const groups = by === 'epic' ? epicGroups(items, all) : by === 'priority' ? priorityGroups(items) : stateGroups(items)
  return groups.filter((group) => group.items.length > 0 || group.epic)
}
