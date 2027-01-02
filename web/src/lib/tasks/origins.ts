import { createContext, useContext, useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { get } from '@/api/client'
import { APIError } from '@/api/types'
import { IN_PANE } from '@/lib/workspace/pane'

// Where the tickets of each project come from. Two rules keep what was meant for one source from going to another:
//
// - A board has the origin with which it was read, and a write sends the one of its board (api/tasks). There is no
//   other place to take one from.
// - When a board gets another origin or is gone, all that is open for it ends at once (OfProject), and nothing of
//   another board. What was typed is put aside before, and ElsewhereNotes shows it to the user.

/** Something that was typed and is not saved. */
export interface Typed {
  /** Left out, it is the project of the OfProject around it. */
  project?: string
  /** And its board. */
  board?: string
  label: string
  text: string
}

interface Holder {
  typed: () => Typed[]
  /** Forgets what is kept for the board, or for all of the project, where that outlives its OfProject. */
  drop?: (project: string, board?: string) => void
}

/** What the daemon told last of each project: its origin, and those of its boards by their ids. */
const known = new Map<string, { origin: string; boards: Map<string, string> }>()
let allEnds = 0
/** What is open, and how to end it. */
const open = new Set<{ current: { project?: string; board?: string; end: () => void } }>()
const holders = new Set<{ current: Holder }>()
const listeners = new Set<() => void>()
const enders = new Set<(project: string, isKept: boolean) => void>()

const emit = () => listeners.forEach((listener) => listener())
const subscribe = (listener: () => void) => {
  listeners.add(listener)
  // Another frame of this window put something aside, or the user closed it there.
  window.addEventListener('storage', listener)
  return () => {
    listeners.delete(listener)
    window.removeEventListener('storage', listener)
  }
}

/** Ends all that is open for the board, or for all boards of the project. What was typed is read first, while it is
 *  still there. */
function end(project: string, board?: string) {
  const isOf = (one: { project?: string; board?: string }) => one.project === project && (board === undefined || one.board === board)
  const typed = [...holders].flatMap((holder) => holder.current.typed()).filter((one) => isOf(one) && one.text.trim() !== '')
  if (typed.length > 0) keep(typed)
  holders.forEach((holder) => holder.current.drop?.(project, board))
  const ended = [...open].filter((one) => isOf(one.current))
  ended.forEach((one) => one.current.end())
  allEnds++
  emit()
  if (ended.length > 0 || typed.length > 0) enders.forEach((told) => told(project, typed.length > 0))
}

/** Whether both can be the origin of the same board. Where the daemon does not know now where a board is, it tells only
 *  the beginning of its origin. */
export const isSameOrigin = (one: string, other: string) => one.startsWith(other) || other.startsWith(one)

/** What the daemon said of one project. With another origin all of it ends. */
export function tellOrigin(project: string, origin: string) {
  const before = known.get(project)
  if (before?.origin === origin) return
  known.set(project, { origin, boards: new Map() })
  if (before) end(project)
}

/** What the daemon said of a project and all of its boards, also of those with a problem: that can pass. Only a board
 *  that is gone, or is another one now, ends what is open for it. */
export function tellBoards(project: string, origin: string, boards: { id: string; origin: string }[]) {
  tellOrigin(project, origin)
  const before = known.get(project)!.boards
  const now = new Map(boards.map((board) => {
    const last = before.get(board.id)
    return [board.id, last?.startsWith(board.origin) ? last : board.origin]
  }))
  known.set(project, { origin, boards: now })
  for (const [id, last] of before) {
    const next = now.get(id)
    if (next === undefined || !isSameOrigin(last, next)) end(project, id)
  }
}

/** All projects that have tickets now. */
export function tellProjects(projects: { name: string; origin: string }[]) {
  for (const project of [...known.keys()]) {
    if (projects.some(({ name }) => name === project)) continue
    known.delete(project)
    end(project)
  }
  projects.forEach(({ name, origin }) => tellOrigin(name, origin))
}

/** Waits for a write to a board of the project. Refused because the tickets come from elsewhere now, the page reads
 *  from where. */
export async function watched<T>(project: string, sent: Promise<T>): Promise<T> {
  try {
    return await sent
  } catch (failure) {
    // Without an answer the next write is refused too, and asks again.
    if (failure instanceof APIError && failure.body.reason === 'elsewhere') void readAnew(project).catch(() => {})
    throw failure
  }
}

async function readAnew(project: string) {
  const { projects } = await get<{ projects: { name: string; origin: string }[] }>('/tasks/projects')
  tellProjects(projects)
  if (!projects.some(({ name }) => name === project)) return
  const told = await get<{ origin: string; boards: { id: string; origin: string }[] }>(`/tasks?${new URLSearchParams({ project })}`)
  tellBoards(project, told.origin, told.boards)
}

/** Goes up when all that is open for the board is to end. Without a board, only the end of the project counts. */
export function useEnds(project: string | undefined, board?: string) {
  const [ends, setEnds] = useState(0)
  const here = { project, board, end: () => setEnds((last) => last + 1) }
  const now = useRef(here)
  now.current = here
  useEffect(() => {
    open.add(now)
    return () => void open.delete(now)
  }, [])
  return ends
}
/** Goes up when that happens to any board. */
export const useAllEnds = () => useSyncExternalStore(subscribe, () => allEnds)
/** Called after it happened, and whether something typed was put aside. */
export function onEnd(told: (project: string, isKept: boolean) => void) {
  enders.add(told)
  return () => void enders.delete(told)
}

/** The project and the board of what is inside, for useTyped. */
export const ProjectOpen = createContext<{ project?: string; board?: string }>({})

/** Names what is typed here and not saved, so that it can be put aside. */
export function useTyped(typed: () => Typed[], drop?: Holder['drop']) {
  const around = useContext(ProjectOpen)
  const holder = { typed: () => typed().map((one) => ({ ...around, ...one })), drop }
  const now = useRef<Holder>(holder)
  now.current = holder
  useEffect(() => {
    holders.add(now)
    return () => void holders.delete(now)
  }, [])
}

// --- What was put aside. The session of the browser has it, so that it also outlives a reload. ---

const KEPT = 'sessionbay.kept-typed'
/** What the browser did not take. */
let untaken = ''
function stored(): string {
  try {
    return untaken || (sessionStorage.getItem(KEPT) ?? '')
  } catch {
    return ''
  }
}
/** The window shows what its panes put aside, once for all. A pane shows only what the window cannot see. */
const shown = () => (IN_PANE ? untaken : stored())

function parsed(raw: string): Typed[] {
  try {
    return raw ? (JSON.parse(raw) as Typed[]) : []
  } catch {
    return []
  }
}

function keep(typed: Typed[]) {
  const next = JSON.stringify([...parsed(stored()), ...typed])
  try {
    sessionStorage.setItem(KEPT, next)
    untaken = ''
  } catch {
    untaken = next
  }
}

export const useKept = (): Typed[] => parsed(useSyncExternalStore(subscribe, shown))

export function dropKept() {
  untaken = ''
  try {
    sessionStorage.removeItem(KEPT)
  } catch {
    // Then it has nothing either.
  }
  emit()
}

/** The login ends. What was typed is not for the next one, and nothing that still comes in puts anything aside. */
export function forgetTyped() {
  known.clear()
  dropKept()
}
