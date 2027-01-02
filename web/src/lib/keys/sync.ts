import { useSyncExternalStore } from 'react'
import { changeShortcuts, getShortcuts } from '@/api/client'
import { errorMessage } from '@/lib/errorMessage'
import { shortcutOf, type KeyCommand } from './registry'
import type { Changed, Keyboard } from './rules'
import { getChanged, onChangedElsewhere, readAll, setChanged, type AllChanged } from './store'

// Brings the keys to the server and from it. A change counts here at once, and is taken back when the
// server refuses it.

/** The new keys of some commands, null for those that they have by default; or null for all of a keyboard. */
export type Edit = Partial<Record<keyof Changed, readonly string[] | null>> | null
interface Pending {
  keyboard: Keyboard
  edit: Edit
}

let confirmed: AllChanged = getChanged()
let pending: readonly Pending[] = []
let problem = ''
/** Counts the changes, so that a list which was read before one is not taken. */
let changes = 0
/** They are sent one after the other, so that the answers come in their order. */
let queue: Promise<unknown> = Promise.resolve()
const listeners = new Set<() => void>()

const withEdit = (all: AllChanged, { keyboard, edit }: Pending): AllChanged => ({
  ...all,
  [keyboard]: edit === null ? {} : Object.fromEntries(Object.entries({ ...all[keyboard], ...edit }).filter(([, keys]) => keys !== null)),
})

function publish() {
  setChanged(pending.reduce(withEdit, confirmed))
  listeners.forEach((listener) => listener())
}

onChangedElsewhere((changed) => {
  changes += 1
  confirmed = changed
  if (pending.length > 0) publish()
})

/** Reads what the server has. Without an answer the last known keys go on. */
export async function loadKeys(): Promise<void> {
  const before = changes
  try {
    const all = readAll(await getShortcuts())
    if (changes !== before) return
    confirmed = all
    problem = ''
  } catch {
    problem = 'The shortcuts could not be read from SessionBay. These are the last ones that this browser knew.'
  }
  publish()
}

/** Keys that are the first ones again are no change to keep. */
const isDefault = (keyboard: Keyboard, id: string, keys: readonly string[]) => keys.join(' ') === shortcutOf(id as KeyCommand)[keyboard].join(' ')
const shortest = (keyboard: Keyboard, edit: Edit): Edit =>
  edit && Object.fromEntries(Object.entries(edit).map(([id, keys]) => [id, keys && isDefault(keyboard, id, keys) ? null : keys]))

export function changeKeys(keyboard: Keyboard, asked: Edit): Promise<unknown> {
  const edit = shortest(keyboard, asked)
  const mine: Pending = { keyboard, edit }
  changes += 1
  pending = [...pending, mine]
  problem = ''
  publish()
  queue = queue.then(async () => {
    try {
      confirmed = readAll(await changeShortcuts(keyboard, edit))
    } catch (failure) {
      problem = `That was not saved: ${errorMessage(failure)}`
    }
    pending = pending.filter((one) => one !== mine)
    publish()
  })
  return queue
}

/** What went wrong last, '' for nothing. */
export const useKeyProblem = () =>
  useSyncExternalStore((listener) => {
    listeners.add(listener)
    return () => void listeners.delete(listener)
  }, () => problem)
