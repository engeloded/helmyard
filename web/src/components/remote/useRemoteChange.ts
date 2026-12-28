import { useEffect, useRef, useState } from 'react'
import { getRemote, removeRemote, setRemote } from '@/api/client'
import type { AccessRule, RemoteRequest, RemoteStatus, RemoteWay } from '@/api/remote'
import { APIError } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'
import { awaitRestart } from '@/lib/restart'

/** An answer from here on is one of a proxy: the restart may have cut off the daemon's own. */
const BAD_GATEWAY = 502
/** The check could not prove the address, which may be right all the same. */
const UNPROVEN = ['sign_in', 'unreachable', 'untrusted_certificate']
/** With Cloudflare a sign-in in front is what is wanted, so only these say that the check could not be made. */
const UNPROVEN_CLOUDFLARE = ['unreachable', 'untrusted_certificate', 'no_connection']
/** With no answer to the change, good ones of the same daemon for so long say that it did not restart. */
const STAYS_MS = 10_000
/** Tailscale and Cloudflare make something first: a certificate, or a tunnel and a name. */
const isSlow = (change: Change) => change?.way === 'tailscale' || change?.way === 'cloudflare'
/** The daemon has answered by then: 10 s for the check, twice as much for the service, and some to spare. With
 *  a slow way what it makes comes on top. */
const answerMs = (change: Change) => (isSlow(change) ? 110_000 : 40_000)

/** Setting up a slow way can go on for 80 s after its answer was lost, so it takes longer to tell that the
 *  daemon stays. Below the 90 s after which the wait gives up. */
const STAYS_SLOW_MS = 85_000

/** An address to set, or null to remove the one there is. With Tailscale the origin is the one that the
 *  daemon named for the port. */
export type Change = { way: 'other'; origin: string } | { way: 'tailscale'; origin: string; port: number } | ({ way: 'cloudflare'; origin: string } & AccessRule) | null

interface Ask {
  change: Change
  anyway: boolean
  leave: boolean
}

export type Step =
  /** unanswered: no answer came, and the daemon did not restart. */
  | { phase: 'idle'; error?: string; reason?: string; command?: string; way?: RemoteWay; how?: string; unanswered?: boolean }
  | { phase: 'sending'; change: Change }
  /** Refused, but the user may say yes to it. */
  | { phase: 'asking'; reason: 'unproven' | 'leave'; says: string; next: Ask }
  /** saved: the daemon said that it saved the change. Without that, the request may never have arrived. */
  | { phase: 'restarting' | 'late'; saved: boolean }
  /** The address of this page is gone, or may be, so nothing is waited for here. */
  | { phase: 'moved'; change: Change; saved: boolean }

const request = (change: NonNullable<Change>, anyway: boolean, leave: boolean): RemoteRequest =>
  change.way === 'tailscale' ? { way: change.way, port: change.port, anyway, leave } : { ...change, anyway, leave }

interface Done {
  onChanged: () => void
  onRestarted: (change: Change, saved: boolean) => void
  /** A setup that was refused may have left a tunnel, which the status lists. */
  onRefused: () => void
}

/** Changes the address, asks what the daemon wants a yes for, and waits for its restart. */
export function useRemoteChange(status: RemoteStatus, { onChanged, onRestarted, onRefused }: Done) {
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
    const now = await awaitRestart(before, getRemote, () => gone.current, saved ? undefined : isSlow(change) ? STAYS_SLOW_MS : STAYS_MS)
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
    const timer = window.setTimeout(() => limit.abort(), answerMs(change))
    try {
      const answer = change ? await setRemote(request(change, anyway, leave), limit.signal) : await removeRemote(leave, limit.signal)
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
        if (change?.way === 'cloudflare') onRefused()
        if (!anyway && (change?.way === 'cloudflare' ? UNPROVEN_CLOUDFLARE : UNPROVEN).includes(reason)) return setStep({ phase: 'asking', reason: 'unproven', says: error.message, next: { ...ask, anyway: true } })
        if (!leave && reason === 'own_address') return setStep({ phase: 'asking', reason: 'leave', says: error.message, next: { ...ask, leave: true } })
        const isHalfDone = reason === 'half_done'
        const says = isHalfDone ? errorMessage(error) : `Not changed: ${errorMessage(error)}`
        setStep({ phase: 'idle', error: says, reason, command: error.body.command, way: change?.way })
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
