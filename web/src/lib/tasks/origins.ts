import { createContext, useContext, useEffect, useRef, useSyncExternalStore } from 'react'
import { get } from '@/api/client'
import { APIError } from '@/api/types'
import { IN_PANE } from '@/lib/workspace/pane'

// Where the tickets of each project come from. Two rules keep what was meant for one source from going to another:
//
// - A board has the origin with which it was read, and a write sends the one of its board (api/tasks). There is no
//   other place to take one from.
// - When a project gets another origin, all that is open for it ends at once (OfProject). What was typed is put
//   aside before, and ElsewhereNotes shows it to the user.

/** Something that was typed and is not saved. */
export interface Typed {
  /** Left out, it is the project of the OfProject around it. */
  project?: string
  label: string
  text: string
}

interface Holder {
  typed: () => Typed[]
  /** Forgets what is kept for the project, where that outlives its OfProject. */
  drop?: (project: string) => void
}

/** What the daemon told last: the origin, and the boards that can be used, where they were read. */
const known = new Map<string, { origin: string; boards?: string[] }>()
/** How often all that was open for a project has ended. */
const ends = new Map<string, number>()
let allEnds = 0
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

/** Ends all that is open for the project. What was typed is read first, while it is still there. */
function end(project: string) {
  const typed = [...holders].flatMap((holder) => holder.current.typed()).filter((one) => one.project === project && one.text.trim() !== '')
  if (typed.length > 0) keep(typed)
  holders.forEach((holder) => holder.current.drop?.(project))
  ends.set(project, (ends.get(project) ?? 0) + 1)
  allEnds++
  emit()
  enders.forEach((told) => told(project, typed.length > 0))
}

/** What the daemon said of one project, with the boards that can be used if it named them. One that is gone ends
 *  what is open as well: its tickets cannot be written any more. An origin that is not known yet says nothing. */
export function tellOrigin(project: string, origin: string | undefined, boards?: string[]) {
  if (!origin) return
  const before = known.get(project)
  const isSame = before?.origin === origin
  known.set(project, { origin, boards: boards ?? (isSame ? before.boards : undefined) })
  if (before && (!isSame || (boards && before.boards?.some((id) => !boards.includes(id))))) end(project)
}

/** All projects that have tickets now. */
export function tellProjects(projects: { name: string; origin?: string }[]) {
  for (const project of [...known.keys()]) {
    if (projects.some(({ name }) => name === project)) continue
    known.delete(project)
    end(project)
  }
  projects.forEach(({ name, origin }) => tellOrigin(name, origin))
}

/** Waits for a write. Refused because the tickets come from elsewhere now, the page reads from where. */
export async function watched<T>(sent: Promise<T>): Promise<T> {
  try {
    return await sent
  } catch (failure) {
    if (failure instanceof APIError && failure.body.reason === 'elsewhere') {
      // Without an answer the next write is refused too, and asks again.
      void get<{ projects: { name: string; origin?: string }[] }>('/tasks/projects').then(({ projects }) => tellProjects(projects), () => {})
    }
    throw failure
  }
}

/** Goes up when all that is open for the project is to end. */
export const useEnds = (project: string | undefined) => useSyncExternalStore(subscribe, () => ends.get(project ?? '') ?? 0)
/** Goes up when that happens to any project. */
export const useAllEnds = () => useSyncExternalStore(subscribe, () => allEnds)
/** Called after it happened, and whether something typed was put aside. */
export function onEnd(told: (project: string, isKept: boolean) => void) {
  enders.add(told)
  return () => void enders.delete(told)
}

/** The project of what is inside, for useTyped. */
export const ProjectOpen = createContext<string | undefined>(undefined)

/** Names what is typed here and not saved, so that it can be put aside. */
export function useTyped(typed: () => Typed[], drop?: Holder['drop']) {
  const around = useContext(ProjectOpen)
  const holder = { typed: () => typed().map((one) => ({ project: around, ...one })), drop }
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
