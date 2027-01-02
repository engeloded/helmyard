import { useEffect, useRef, useSyncExternalStore } from 'react'
import { get } from '@/api/client'
import { APIError } from '@/api/types'

// Where the tickets of each project come from. Every write sends back the one that the page holds, and the daemon
// refuses another one. The page takes a new one only while nothing typed for the project is unsaved, and then
// reads all of it anew: so what was typed for one source never goes to another one that the user did not see.

/** Something that was typed and is not saved. Without a project it can be of any. */
export interface Typed {
  project?: string
  label: string
  /** "" where there is no text to keep, such as for an order. */
  text: string
}

/** The one that writes send. */
const held = new Map<string, string>()
/** The one that the daemon told last. */
const told = new Map<string, string>()
/** How often a project got another one. */
const changes = new Map<string, number>()
/** Projects whose last write was refused for it. */
const refused = new Set<string>()
const holders = new Set<{ current: () => Typed[] }>()
const listeners = new Set<() => void>()
const takers = new Set<(project: string) => void>()

const emit = () => listeners.forEach((listener) => listener())
const subscribe = (listener: () => void) => {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}
const typedNow = () => [...holders].flatMap((holder) => holder.current())

/** Takes the new ones of the projects that nothing typed holds. */
function take() {
  for (const [project, origin] of told) {
    if (held.get(project) === origin || typedNow().some((one) => (one.project ?? project) === project)) continue
    held.set(project, origin)
    changes.set(project, (changes.get(project) ?? 0) + 1)
    // Only after a refusal: then what the user did was not done, which is to be said.
    if (refused.delete(project)) takers.forEach((taker) => taker(project))
    emit()
  }
}

export const originOf = (project: string) => held.get(project)

/** What the daemon said with an answer. */
export function tellOrigin(project: string, origin?: string) {
  if (!origin) return
  told.set(project, origin)
  if (held.has(project)) return take()
  held.set(project, origin)
}

/** Waits for a write of the project. Refused because the tickets come from elsewhere now, the new origin is read. */
export async function watched<T>(project: string, sent: Promise<T>): Promise<T> {
  try {
    return await sent
  } catch (failure) {
    if (failure instanceof APIError && failure.body.reason === 'elsewhere') {
      refused.add(project)
      emit()
      void get<{ projects: { name: string; origin?: string }[] }>('/tasks/projects').then(
        ({ projects }) => projects.forEach(({ name, origin }) => tellOrigin(name, origin)),
        () => {},
      )
    }
    throw failure
  }
}

/** Goes up when the project got another origin: what was read before is then not shown any more. */
export const useOriginChanges = (project: string | undefined) => useSyncExternalStore(subscribe, () => changes.get(project ?? '') ?? 0)
/** Whether a write was refused, and what was typed keeps the page from reading anew by itself. */
export const useIsRefused = () => useSyncExternalStore(subscribe, () => refused.size > 0)
/** Called when a refused page read the new tickets by itself. */
export function onTaken(taker: (project: string) => void) {
  takers.add(taker)
  return () => void takers.delete(taker)
}

/** Has the page hold the origin of what is typed here, for as long as it is unsaved. */
export function useTyped(typed: () => Typed[]) {
  const now = useRef(typed)
  now.current = typed
  // Later: an effect that begins anew ends first, and its text is not gone for that moment.
  const later = () => queueMicrotask(take)
  useEffect(() => {
    holders.add(now)
    return () => {
      holders.delete(now)
      later()
    }
  }, [])
  useEffect(later)
}

// --- Reading anew with something typed: the page is loaded again, as an installed app has no button for it ---

const KEPT = 'sessionbay.kept-typed'
let reloading = false
/** While it loads anew the browser has nothing to ask: the text is kept. */
export const isReloading = () => reloading

export function keptTyped(): Typed[] {
  try {
    return JSON.parse(sessionStorage.getItem(KEPT) ?? '[]') as Typed[]
  } catch {
    return []
  }
}

export const dropKept = () => sessionStorage.removeItem(KEPT)

export function readAnew() {
  // What an earlier time kept, and was not closed, stays with it.
  const typed = [...keptTyped(), ...typedNow().filter(({ text }) => text.trim() !== '')]
  // Where it cannot be kept this throws, and the page stays as it is.
  sessionStorage.setItem(KEPT, JSON.stringify(typed))
  reloading = true
  window.location.reload()
}
