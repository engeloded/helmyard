import { useEffect, useRef, useState } from 'react'
import { applyConfig, getConfig, saveConfig } from '@/api/client'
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

/** Sets listen to this computer only and restarts the daemon. `address` is where it listens now. */
export function useClosePlainAddress({ onChanged, onClosed }: Done) {
  const [step, setStep] = useState<CloseStep>({ phase: 'idle' })
  const running = useRef(false)
  /** The start of the daemon when the file was written, from when on only the restart is asked for. */
  const written = useRef<string | null>(null)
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

  const restart = async (before: string) => {
    let answered = false
    try {
      const answer = await applyConfig()
      if (gone.current) return
      if (!answer.restarting) return closed()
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
    if (now.started_at === before) return setStep({ phase: 'saved', error: 'No answer came, and Helmyard did not restart.' })
    closed()
  }

  /** Writes the change. Gives the start time of the daemon when only its restart is left, else null. */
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
    written.current = saved.started_at
    if (saved.restart.needed && !saved.restart.available) {
      setStep({ phase: 'restart-by-hand', how: saved.restart.how ?? '' })
      return null
    }
    return saved.started_at
  }

  const close = async (address: string) => {
    if (running.current) return
    running.current = true
    const retry = step.phase === 'saved' ? written.current : null
    setStep({ phase: 'working' })
    try {
      const before = retry ?? (await write(`${THIS_MACHINE}:${readListen(address).port}`))
      if (before !== null && !gone.current) await restart(before)
    } catch (error) {
      if (gone.current) return
      const changed = error instanceof APIError && error.body.reason === 'config_changed'
      setStep({ phase: 'idle', error: changed ? 'The configuration was changed meanwhile, so nothing was written. Press the button again.' : saidBy(error) })
    } finally {
      running.current = false
    }
  }

  return { step, close }
}
