import type { Task } from '@/api/tasks'
import { isClosed } from './groups'

/** How the tickets of a list hang together. */
export interface Relations {
  known: ReadonlyMap<string, Task>
  /** By key, the tickets of the list that it holds. */
  parts: ReadonlyMap<string, Task[]>
  /** By key, the open tickets of the list that wait for it. */
  waiting: ReadonlyMap<string, Task[]>
}

const NONE: Task[] = []

export function relate(tasks: Task[]): Relations {
  const parts = new Map<string, Task[]>()
  const waiting = new Map<string, Task[]>()
  const put = (to: Map<string, Task[]>, key: string, task: Task) => to.set(key, [...(to.get(key) ?? []), task])
  for (const task of tasks) {
    if (task.parent) put(parts, task.parent, task)
    if (!isClosed(task.state)) for (const { key } of task.blocked_by) if (key) put(waiting, key, task)
  }
  return { known: new Map(tasks.map((task) => [task.key, task])), parts, waiting }
}

export const partsOf = (relations: Relations, key: string) => relations.parts.get(key) ?? NONE
export const waitingFor = (relations: Relations, key: string) => relations.waiting.get(key) ?? NONE

/** It stands for other tickets, so nobody works on it as such. */
export const isHolder = (relations: Relations, task: Task) => task.is_epic || (task.parts?.total ?? 0) > 0 || partsOf(relations, task.key).length > 0

/** Whether it waits for something, also where the source did not say for what. */
export const isBlocked = (task: Task) => !isClosed(task.state) && (task.blocked_by.length > 0 || Boolean(task.more?.includes('depends_on')))

/** What holds it, the nearest first. A source can have tickets that hold each other. */
export function holdersOf(relations: Relations, task: Pick<Task, 'key' | 'parent'>): string[] {
  const up: string[] = []
  for (let key = task.parent; key && key !== task.key && !up.includes(key); key = relations.known.get(key)?.parent) up.push(key)
  return up
}

/** The ticket, all that it waits for, and all that wait for it, over any number of steps. */
export function chainOf(relations: Relations, start: string): ReadonlySet<string> {
  const along = (next: (key: string) => string[]) => {
    const found = new Set([start])
    for (const key of found) for (const one of next(key)) found.add(one)
    return found
  }
  const before = along((key) => relations.known.get(key)?.blocked_by.map((ref) => ref.key) ?? [])
  const after = along((key) => waitingFor(relations, key).map((task) => task.key))
  return new Set([...before, ...after])
}

/** How many steps come before each ticket: 0 can start now. What waits in a circle counts only
 *  up to where the circle closes. */
export function stepsOf(relations: Relations): (task: Task) => number {
  const known = new Map<string, number>()
  const steps = (task: Task): number => {
    const last = known.get(task.key)
    if (last !== undefined) return last
    if (!isBlocked(task)) return 0
    known.set(task.key, 0)
    const before = task.blocked_by.map(({ key }) => relations.known.get(key)).filter((one) => one !== undefined)
    const found = 1 + Math.max(0, ...before.map(steps))
    known.set(task.key, found)
    return found
  }
  return steps
}
