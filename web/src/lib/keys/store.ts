import { useSyncExternalStore } from 'react'
import { runsInstalled } from '@/lib/installHelp'
import { isMac } from '@/lib/platform'
import { chordIn, counts, hasChord, keysOf, readChanged, type Changed, type Here, type Keyboard } from './rules'
import { printChord } from './chord'
import { shortcutOf, type Key, type KeyCommand } from './registry'

// The keys that the user chose, as this browser knows them. They are kept in its storage, whose event tells
// every other window and pane of a change at once, and which has them before the server has answered.

export type AllChanged = Record<Keyboard, Changed>

const STORAGE_KEY = 'sessionbay-keys'
export const NOTHING_CHANGED: AllChanged = { mac: {}, other: {} }

export function readAll(raw: unknown): AllChanged {
  const { mac, other } = (typeof raw === 'object' && raw !== null ? raw : {}) as Partial<Record<Keyboard, unknown>>
  return { mac: readChanged(mac, 'mac'), other: readChanged(other, 'other') }
}

function recall(text: string | null): AllChanged {
  try {
    return text ? readAll(JSON.parse(text)) : NOTHING_CHANGED
  } catch {
    return NOTHING_CHANGED
  }
}

function kept(): AllChanged {
  try {
    return recall(window.localStorage.getItem(STORAGE_KEY))
  } catch {
    return NOTHING_CHANGED // without storage the keys hold for this page alone
  }
}

let now = kept()
const listeners = new Set<() => void>()
const others = new Set<(changed: AllChanged) => void>()

export const getChanged = () => now

export function setChanged(next: AllChanged) {
  now = next
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next))
  } catch {
    // They hold for this page then.
  }
  listeners.forEach((listener) => listener())
}

window.addEventListener('storage', (event) => {
  if (event.key !== STORAGE_KEY && event.key !== null) return
  now = recall(event.newValue)
  listeners.forEach((listener) => listener())
  others.forEach((listener) => listener(now))
})

const subscribe = (listener: () => void) => {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}

/** Calls back when another window or pane has changed the keys. */
export const onChangedElsewhere = (listener: (changed: AllChanged) => void) => {
  others.add(listener)
  return () => void others.delete(listener)
}

export const useChanged = () => useSyncExternalStore(subscribe, getChanged)

export const thisKeyboard = (): Keyboard => (isMac() ? 'mac' : 'other')

export const keysHere = (id: KeyCommand): readonly Key[] => keysOf(id, now[thisKeyboard()], thisKeyboard())

/** Whether a command has that chord now. */
export const hasKey = (id: KeyCommand, chord: string, terminal: boolean) => {
  const keys = keysHere(id)
  // Most keys that are pressed are nobody's: only for the others the window is asked what it is.
  return keys.some((key) => chordIn(key) === chord) && hasChord(keys, chord, { installed: runsInstalled(), terminal })
}

/** The first keys of a command that work in this window, as its keyboard writes them; '' without any. Keys
 *  that another command would take there are left out. */
export function shownKeys(id: KeyCommand, taken?: KeyCommand): string {
  const here: Here = { installed: runsInstalled(), terminal: shortcutOf(id).place === 'terminal' }
  const isFree = (key: Key) => !taken || !hasChord(keysHere(taken), chordIn(key), here)
  const first = keysHere(id).find((key) => counts(key, here) && isFree(key))
  return first ? printChord(chordIn(first), isMac()) : ''
}

/** The same for a page that shows them, and hears of every change. */
export function useShownKeys() {
  useChanged()
  return shownKeys
}

/** What a button does, with its keys if it has any. */
export function useLabel() {
  const shown = useShownKeys()
  return (words: string, id: KeyCommand, taken?: KeyCommand) => {
    const keys = shown(id, taken)
    return keys ? `${words} (${keys})` : words
  }
}
