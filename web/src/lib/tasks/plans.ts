import type { TaskPlan } from '@/api/tasks'

/** The shortest move that turns one order of an epic's tickets into another, null if they are the same. */
export function orderPlan(epic: string, before: string[], after: string[]): TaskPlan | null {
  const first = after.findIndex((key, i) => key !== before[i])
  if (first < 0) return null
  let end = after.length
  while (after[end - 1] === before[end - 1]) end--
  return { move: { keys: after.slice(first, end), from: epic, to: epic, ...(after[end] && { before: after[end] }) } }
}

/** So many parts are offered at first, from the text of the ticket. */
const MOST_OFFERED = 4

/** The items of the lists in a text, as titles for what a ticket could be split into. */
export function partsIn(text: string): string[] {
  const items = [...text.matchAll(/^[ \t]*(?:[-*+]|\d+[.)])[ \t]+(?:\[[ xX]\][ \t]+)?(.+)$/gm)].map((found) => found[1].replace(/[*_`]/g, '').trim()).filter(Boolean)
  return items.length >= 2 ? items.slice(0, MOST_OFFERED) : []
}

/** The list with one entry a step earlier or later. */
export function shifted<T>(list: T[], at: number, step: -1 | 1): T[] {
  const to = at + step
  if (to < 0 || to >= list.length) return list
  const next = [...list]
  ;[next[at], next[to]] = [next[to], next[at]]
  return next
}
