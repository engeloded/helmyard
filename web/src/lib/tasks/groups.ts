import type { Task, TaskState } from '@/api/tasks'

export const STATES: { state: TaskState; name: string }[] = [
  { state: 'doing', name: 'In progress' },
  { state: 'todo', name: 'To do' },
  { state: 'later', name: 'Later' },
  { state: 'done', name: 'Done' },
  { state: 'dropped', name: 'Dropped' },
]

export const isClosed = (state: TaskState | undefined) => state === 'done' || state === 'dropped'

/** Whether every word is somewhere in what the row shows. */
export function matches(task: Task, words: string): boolean {
  const extra = Object.values(task.extra ?? {}).flat()
  const said = [task.key, task.title, task.type, task.status, task.priority?.name, ...task.labels, ...task.people, ...extra].join('\n').toLowerCase()
  return words.toLowerCase().split(/\s+/).every((word) => said.includes(word))
}

/** The ticket that has the typed key comes before those that only mention it. */
export function fitting(tasks: Task[], words: string): Task[] {
  const isIt = ({ key }: Task) => Number(key.toLowerCase() === words.toLowerCase())
  return tasks.filter((task) => matches(task, words)).sort((a, b) => isIt(b) - isIt(a))
}
