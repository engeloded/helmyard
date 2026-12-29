import { useCallback, useEffect, useSyncExternalStore } from 'react'
import { getAlertSwitches, setAlertSwitch } from '@/api/client'
import type { AlertKind, AlertSwitch } from '@/api/types'
import { ALERT_KINDS } from '@/lib/alertKinds'
import { errorMessage } from '@/lib/errorMessage'

export interface AlertSwitchesState {
  /** Those that can be shown, null until they are read. */
  switches: AlertSwitch[] | null
  set: (kind: AlertKind, on: boolean) => void
  error: string
}

interface Change {
  kind: AlertKind
  on: boolean
}

// One state for the bell and the Settings, which can be on the page together: what the daemon said
// last, and over it the changes that it has not answered yet.
interface Store {
  confirmed: AlertSwitch[] | null
  pending: Change[]
  error: string
  shown: Pick<AlertSwitchesState, 'switches' | 'error'>
  /** The changes are sent one after the other, so that the answers come in their order. */
  queue: Promise<unknown>
  /** Counts the changes, so that a list read before one is not taken. */
  changes: number
}

const empty = (): Store => ({ confirmed: null, pending: [], error: '', shown: { switches: null, error: '' }, queue: Promise.resolve(), changes: 0 })

let store = empty()
const listeners = new Set<() => void>()

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
    // Nothing shows it any more: what comes later is read anew.
    if (listeners.size === 0) store = empty()
  }
}

function publish(into: Store) {
  const list = into.confirmed?.map((one) => into.pending.reduce((now, change) => (change.kind === now.kind ? { ...now, on: change.on } : now), one))
  into.shown = { switches: list?.filter((one) => ALERT_KINDS[one.kind]) ?? null, error: into.error }
  listeners.forEach((listener) => listener())
}

async function read(into: Store) {
  const before = into.changes
  try {
    const list = await getAlertSwitches()
    // A change made meanwhile knows more than this.
    if (into.changes !== before) return
    into.confirmed = list
    into.error = ''
  } catch {
    into.error = 'The choice of alerts could not be read'
  }
  publish(into)
}

function change(into: Store, wanted: Change) {
  into.changes += 1
  into.pending.push(wanted)
  into.error = ''
  publish(into)
  into.queue = into.queue.then(async () => {
    try {
      into.confirmed = await setAlertSwitch(wanted.kind, wanted.on)
    } catch (failure) {
      into.error = errorMessage(failure)
    }
    into.pending.splice(into.pending.indexOf(wanted), 1)
    publish(into)
  })
}

/** The kinds of alert that the user wants. Read each time `active` becomes true, so that what was
 *  changed elsewhere shows. */
export function useAlertSwitches(active: boolean): AlertSwitchesState {
  const shown = useSyncExternalStore(subscribe, () => store.shown)
  useEffect(() => {
    if (active) void read(store)
  }, [active])
  const set = useCallback((kind: AlertKind, on: boolean) => change(store, { kind, on }), [])
  return { ...shown, set }
}
