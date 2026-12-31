import { useEffect, useRef, useState } from 'react'
import { applyConfig, getConfig, getRemote, lookAtRemote, saveConfig } from '@/api/client'
import { APIError, type ConfigFile } from '@/api/types'
import { setValue } from '@/lib/config/configText'
import { errorMessage } from '@/lib/errorMessage'
import { readListen, THIS_MACHINE } from '@/lib/listen'
import { awaitRestart } from '@/lib/restart'

/** An answer from here on is one of a proxy: the restart may have cut off the daemon's own. */
const BAD_GATEWAY = 502
/** With no answer to the restart, good ones of the same daemon for so long say that it did not restart. */
const STAYS_MS = 10_000

export type CloseStep =
  | { phase: 'idle'; error?: string }
  | { phase: 'working' }
  /** The daemon does not offer it any more. Nothing was written. */
  | { phase: 'unavailable'; warning?: string }
  /** The file cannot be changed from here. Nothing was. */
  | { phase: 'by-hand'; path: string; why: string }
  | { phase: 'other-changes' }
  /** Written, and the restart was refused or did not happen. */
  | { phase: 'saved'; error: string }
  | { phase: 'restart-by-hand'; how: string }
  | { phase: 'restarting' | 'late' | 'done' }

interface Done {
  /** The file was written. */
  onChanged?: () => void
  onClosed: () => void
}

const saidBy = (error: unknown) =>
  error instanceof APIError && error.body.problems?.length ? error.body.problems.map((p) => `${p.path ? `${p.path}: ` : ''}${p.reason}`).join(' ') : errorMessage(error)

/** The file is ahead of the daemon only by the change that this makes, so a restart is all that is left. */
const isOnlyOurs = (file: ConfigFile, listen: string) => file.changed.length === 1 && file.changed[0] === 'listen' && file.settings?.listen === listen

/** The only proof that it is closed: the file says so, and the daemon runs with the file. */
const runsIt = (file: ConfigFile, listen: string) => file.settings?.listen === listen && !file.restart.needed

/** Sets listen to this computer only and restarts the daemon. */
export function useClosePlainAddress({ onChanged, onClosed }: Done) {
  const [step, setStep] = useState<CloseStep>({ phase: 'idle' })
  const running = useRef(false)
  const gone = useRef(false)
  useEffect(() => {
    gone.current = false
    return () => {
      gone.current = true
    }
  }, [])

  const closed = () => {
    setStep({ phase: 'done' })
    onClosed()
  }

  /** Says how it went, by the configuration as it was read last. */
  const judge = (now: ConfigFile, listen: string) => {
    if (runsIt(now, listen)) return closed()
    setStep({ phase: 'idle', error: `SessionBay does not run with listen: ${listen}. Look at the Settings.` })
  }

  const restart = async (before: string, listen: string) => {
    let answered = false
    try {
      const answer = await applyConfig()
      if (gone.current) return
      if (!answer.restarting) {
        const now = await getConfig()
        if (!gone.current) judge(now, listen)
        return
      }
      before = answer.started_at
      answered = true
    } catch (error) {
      if (gone.current) return
      if (error instanceof APIError && error.status < BAD_GATEWAY) return setStep({ phase: 'saved', error: saidBy(error) })
      // The restart may have cut the answer off.
    }
    setStep({ phase: 'restarting' })
    const now = await awaitRestart(before, getConfig, () => gone.current, answered ? undefined : STAYS_MS)
    if (gone.current) return
    if (!now) return setStep({ phase: 'late' })
    if (now.started_at === before) return setStep({ phase: 'saved', error: 'No answer came, and SessionBay did not restart.' })
    judge(now, listen)
  }

  /** Reads the file and writes the change. Gives the start time of the daemon when a restart is left, else null. */
  const write = async (listen: string): Promise<string | null> => {
    const file = await getConfig()
    if (gone.current) return null
    const byHand = (why: string) => {
      setStep({ phase: 'by-hand', path: file.path, why })
      return null
    }
    if (file.withheld || !file.valid || !file.settings) return byHand(file.withheld ?? 'it is not valid')
    if (file.restart.needed && !isOnlyOurs(file, listen)) {
      setStep({ phase: 'other-changes' })
      return null
    }
    if (runsIt(file, listen)) {
      closed()
      return null
    }
    let saved = file
    if (!file.restart.needed) {
      let text: string
      try {
        text = setValue(file.text, ['listen'], listen)
      } catch (error) {
        return byHand(errorMessage(error))
      }
      saved = await saveConfig(text, file.revision)
      if (gone.current) return null
      onChanged?.()
    }
    if (saved.restart.needed && !saved.restart.available) {
      setStep({ phase: 'restart-by-hand', how: saved.restart.how ?? '' })
      return null
    }
    return saved.started_at
  }

  /** The daemon no longer offers it. What became of it is in the configuration. */
  const explain = async (listen: string, warning?: string) => {
    const file = await getConfig()
    if (gone.current) return
    if (runsIt(file, listen)) return closed()
    if (file.settings?.listen === listen) return setStep({ phase: 'saved', error: warning || 'SessionBay cannot check the remote address right now' })
    setStep({ phase: 'unavailable', warning })
  }

  /** The status now, or null when the card has said why there is none to go by. */
  const freshStatus = async () => {
    // The status that the card shows can be old, and an address that is not well now must not be the only one.
    const status = await getRemote()
    if (!status.open_listen || status.way !== 'tailscale') return status
    // The daemon looks at Tailscale only now and then, so it is asked to look before it is believed.
    try {
      await lookAtRemote()
    } catch (error) {
      // The file can have our change from an earlier click.
      if (!gone.current) await explain(`${THIS_MACHINE}:${readListen(status.open_listen).port}`, `Tailscale could not be asked: ${saidBy(error)}`)
      return null
    }
    return getRemote()
  }

  /** `open` is the plain address as the card names it, for when the daemon does not name it any more. */
  const close = async (open: string) => {
    if (running.current) return
    running.current = true
    setStep({ phase: 'working' })
    try {
      const status = await freshStatus()
      if (!status || gone.current) return
      const listen = `${THIS_MACHINE}:${readListen(status.open_listen || open).port}`
      if (!status.open_listen) return await explain(listen, status.warning)
      const before = await write(listen)
      if (before !== null && !gone.current) await restart(before, listen)
    } catch (error) {
      if (gone.current) return
      const changed = error instanceof APIError && error.body.reason === 'config_changed'
      setStep({ phase: 'idle', error: changed ? 'The configuration was changed meanwhile, so nothing was written. Press the button again.' : saidBy(error) })
    } finally {
      running.current = false
    }
  }

  const reset = () => setStep({ phase: 'idle' })

  return { step, close, reset }
}
