import { useCallback, useEffect, useRef, useState } from 'react'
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

const withOne = (list: AlertSwitch[], kind: AlertKind, on: boolean) => list.map((one) => (one.kind === kind ? { ...one, on } : one))

/** The kinds of alert that the user wants. Read each time `active` becomes true, so that what was
 *  changed elsewhere shows. */
export function useAlertSwitches(active: boolean): AlertSwitchesState {
  const [all, setAll] = useState<AlertSwitch[] | null>(null)
  const [error, setError] = useState('')
  // What the daemon said last, to put a switch back to.
  const confirmed = useRef<AlertSwitch[]>([])
  // The number of the latest change, in all and of each kind: an older answer says nothing any more.
  const latest = useRef(0)
  const latestOf = useRef(new Map<AlertKind, number>())

  useEffect(() => {
    if (!active) return
    let gone = false
    const since = latest.current
    void (async () => {
      try {
        const list = await getAlertSwitches()
        // A change made meanwhile knows more than this.
        if (gone || latest.current !== since) return
        confirmed.current = list
        setAll(list)
        setError('')
      } catch {
        if (!gone) setError('The choice of alerts could not be read')
      }
    })()
    return () => {
      gone = true
    }
  }, [active])

  const set = useCallback((kind: AlertKind, on: boolean) => {
    const change = ++latest.current
    latestOf.current.set(kind, change)
    setAll((list) => list && withOne(list, kind, on))
    setError('')
    void (async () => {
      try {
        const list = await setAlertSwitch(kind, on)
        if (change !== latest.current) return
        confirmed.current = list
        setAll(list)
      } catch (failure) {
        if (latestOf.current.get(kind) !== change) return
        const before = confirmed.current.find((one) => one.kind === kind)
        if (before) setAll((list) => list && withOne(list, kind, before.on))
        setError(errorMessage(failure))
      }
    })()
  }, [])

  return { switches: all && all.filter((one) => ALERT_KINDS[one.kind]), set, error }
}
