import { useEffect, useRef, useState } from 'react'
import { getRemote, removeRemote, setRemote } from '@/api/client'
import type { RemoteStatus } from '@/api/remote'
import { APIError } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'
import { awaitRestart } from '@/lib/restart'

/** An answer from here on is one of a proxy: the restart may have cut off the daemon's own. */
const BAD_GATEWAY = 502
/** The check could not prove the address, which may be right all the same. */
const UNPROVEN = ['sign_in', 'unreachable', 'untrusted_certificate']

/** An address to set, or null to remove the one there is. */
export type Change = { origin: string } | null

interface Ask {
  change: Change
  anyway: boolean
  leave: boolean
}

export type Step =
  | { phase: 'idle'; error?: string; how?: string }
  | { phase: 'sending'; change: Change }
  /** Refused, but the user may say yes to it. */
  | { phase: 'asking'; reason: 'unproven' | 'leave'; says: string; next: Ask }
  | { phase: 'restarting' | 'late' }
  /** The address of this page is gone, so nothing is waited for here. */
  | { phase: 'moved'; change: Change }

/** Changes the address, asks what the daemon wants a yes for, and waits for its restart. */
export function useRemoteChange(status: RemoteStatus, { onChanged, onRestarted }: { onChanged: () => void; onRestarted: () => void }) {
  const [step, setStep] = useState<Step>({ phase: 'idle' })
  const gone = useRef(false)
  useEffect(() => {
    gone.current = false
    return () => {
      gone.current = true
    }
  }, [])

  const waitFor = async (before: string) => {
    setStep({ phase: 'restarting' })
    const now = await awaitRestart(before, getRemote, () => gone.current)
    if (gone.current) return
    if (!now) return setStep({ phase: 'late' })
    setStep({ phase: 'idle' })
    onRestarted()
  }

  const send = async (ask: Ask) => {
    const { change, anyway, leave } = ask
    setStep({ phase: 'sending', change })
    let before = status.started_at
    try {
      const answer = change ? await setRemote({ way: 'other', origin: change.origin, anyway, leave }) : await removeRemote(leave)
      if (gone.current) return
      if (!answer.restarting) {
        setStep({ phase: 'idle', how: answer.how })
        return onChanged()
      }
      before = answer.started_at
    } catch (error) {
      if (gone.current) return
      if (error instanceof APIError && error.status < BAD_GATEWAY) {
        const reason = error.body.reason ?? ''
        if (!anyway && UNPROVEN.includes(reason)) return setStep({ phase: 'asking', reason: 'unproven', says: error.message, next: { ...ask, anyway: true } })
        if (!leave && reason === 'own_address') return setStep({ phase: 'asking', reason: 'leave', says: error.message, next: { ...ask, leave: true } })
        return setStep({ phase: 'idle', error: errorMessage(error) })
      }
    }
    // With a yes to leaving, this page cannot hear of the daemon again.
    if (leave) return setStep({ phase: 'moved', change })
    await waitFor(before)
  }

  return {
    step,
    start: (change: Change) => void send({ change, anyway: false, leave: false }),
    yes: () => {
      if (step.phase === 'asking') void send(step.next)
    },
    no: () => setStep({ phase: 'idle' }),
  }
}
