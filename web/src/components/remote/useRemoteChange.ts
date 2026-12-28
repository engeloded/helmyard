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
/** With no answer to the change, this many good ones of the same daemon say that it did not restart. */
const STAYS = 10
/** The daemon has answered by then: 10 s for the check, twice as much for the service, and some to spare. */
const ANSWER_MS = 40_000

/** An address to set, or null to remove the one there is. */
export type Change = { origin: string } | null

interface Ask {
  change: Change
  anyway: boolean
  leave: boolean
}

export type Step =
  /** unanswered: no answer came, and the daemon did not restart. */
  | { phase: 'idle'; error?: string; how?: string; unanswered?: boolean }
  | { phase: 'sending'; change: Change }
  /** Refused, but the user may say yes to it. */
  | { phase: 'asking'; reason: 'unproven' | 'leave'; says: string; next: Ask }
  /** saved: the daemon said that it saved the change. Without that, the request may never have arrived. */
  | { phase: 'restarting' | 'late'; saved: boolean }
  /** The address of this page is gone, or may be, so nothing is waited for here. */
  | { phase: 'moved'; change: Change; saved: boolean }

/** Changes the address, asks what the daemon wants a yes for, and waits for its restart. */
export function useRemoteChange(status: RemoteStatus, { onChanged, onRestarted }: { onChanged: () => void; onRestarted: (change: Change, saved: boolean) => void }) {
  const [step, setStep] = useState<Step>({ phase: 'idle' })
  const gone = useRef(false)
  useEffect(() => {
    gone.current = false
    return () => {
      gone.current = true
    }
  }, [])

  const waitFor = async (before: string, change: Change, saved: boolean) => {
    setStep({ phase: 'restarting', saved })
    const now = await awaitRestart(before, getRemote, () => gone.current, saved ? undefined : STAYS)
    if (gone.current) return
    if (!now) return setStep({ phase: 'late', saved })
    if (now.started_at === before) {
      setStep({ phase: 'idle', unanswered: true })
      return onChanged()
    }
    setStep({ phase: 'idle' })
    onRestarted(change, saved)
  }

  const send = async (ask: Ask) => {
    const { change, anyway, leave } = ask
    setStep({ phase: 'sending', change })
    let before = status.started_at
    let saved = false
    // A connection can hang without an end, as when a phone changes its network.
    const limit = new AbortController()
    const timer = window.setTimeout(() => limit.abort(), ANSWER_MS)
    try {
      const answer = change ? await setRemote({ way: 'other', origin: change.origin, anyway, leave }, limit.signal) : await removeRemote(leave, limit.signal)
      if (gone.current) return
      if (!answer.restarting) {
        setStep({ phase: 'idle', how: answer.how })
        return onChanged()
      }
      before = answer.started_at
      saved = true
    } catch (error) {
      if (gone.current) return
      if (error instanceof APIError && error.status < BAD_GATEWAY) {
        const reason = error.body.reason ?? ''
        if (!anyway && UNPROVEN.includes(reason)) return setStep({ phase: 'asking', reason: 'unproven', says: error.message, next: { ...ask, anyway: true } })
        if (!leave && reason === 'own_address') return setStep({ phase: 'asking', reason: 'leave', says: error.message, next: { ...ask, leave: true } })
        const isHalfDone = reason === 'half_done'
        setStep({ phase: 'idle', error: isHalfDone ? errorMessage(error) : `Not changed: ${errorMessage(error)}` })
        if (isHalfDone) onChanged()
        return
      }
    } finally {
      window.clearTimeout(timer)
    }
    // With a yes to leaving, this page cannot hear of the daemon again.
    if (leave) return setStep({ phase: 'moved', change, saved })
    await waitFor(before, change, saved)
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
