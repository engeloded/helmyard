import { useEffect, useState } from 'react'
import { answerChatPlan, getChatPlan } from '@/api/client'
import { APIError, type ChatPlan, type ChatPlanChoice, type ChatRefusal } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'

const PLAN_MS = 2000
/** So long nothing can be chosen for a new plan, for a tap that was meant for what was there
 *  before. */
export const NEW_PLAN_MS = 1000

export interface PlanState {
  /** It was there long enough for a tap to be meant for it. */
  ready: boolean
  step: 'open' | 'sending' | 'sent' | 'unsure'
  /** The number of the choice that was made last, 0 for closing the dialog. */
  chosen: number | null
  /** The line for the user's own words is open. */
  writing: boolean
  own: string
  /** These words were sent, and may have arrived. */
  sentBefore: boolean
  problem: string | null
}

const CHANGED = 'This plan is not on the agent’s screen now, so nothing was sent.'
const REFUSALS: Partial<Record<ChatRefusal, string>> = {
  'not-found': 'SessionBay cannot type into this session. Answer in Terminal.',
  dead: 'The session has ended.',
  question: CHANGED,
  busy: 'Somebody types in Terminal, or something else is on its way to this session, so nothing was sent. Try again in a moment.',
  answered: 'This had its answer already, maybe from another device, so nothing was sent. Look again.',
  subagent: 'Terminal shows a subagent. Go back to the main agent there, then answer.',
  'side-pane': 'Terminal is in the pane beside the conversation. Leave it there, then answer.',
}
const NOT_READY = 'The agent could not take it now, so nothing was sent. Try again.'

/** The daemon's name for the last look at each session's screen. */
const readings = new Map<string, string>()

/** PlanForm is the user's answer to one plan. It outlives the page's components, so that a look
 *  at the terminal loses nothing. */
export class PlanForm {
  private state: PlanState = { ready: false, step: 'open', chosen: null, writing: false, own: '', sentBefore: false, problem: null }
  private listeners = new Set<() => void>()

  private settling: ReturnType<typeof setTimeout> | undefined

  /** `own` are words that no plan is known to have got. */
  constructor(
    private readonly sessionId: string,
    private readonly plan: string,
    own: string,
    sentBefore: boolean,
  ) {
    this.state = { ...this.state, own, sentBefore, writing: own !== '' }
    this.wait()
  }

  private wait() {
    clearTimeout(this.settling)
    this.settling = setTimeout(() => this.set({ ready: true }), NEW_PLAN_MS)
  }

  /** Waits anew when the plan was not there long enough yet. */
  readonly settle = () => {
    if (!this.state.ready) this.wait()
  }

  readonly get = () => this.state

  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => void this.listeners.delete(listener)
  }

  private set(change: Partial<PlanState>) {
    this.state = { ...this.state, ...change }
    this.listeners.forEach((listener) => listener())
  }

  readonly write = (own: string) => this.set({ own, sentBefore: false, problem: null })

  readonly reopen = () => this.set({ step: 'open', chosen: null, problem: null })

  /** Makes a choice, or opens the line for one that takes words. */
  readonly choose = (choice: ChatPlanChoice) => {
    if (!this.state.ready || this.state.step !== 'open') return
    if (choice.own) this.set({ writing: !this.state.writing, problem: null })
    else void this.send(choice.number, choice.label, '')
  }

  readonly sendOwn = (choice: ChatPlanChoice) => {
    const own = this.state.own.trim()
    if (own) void this.send(choice.number, choice.label, own)
  }

  readonly cancel = () => void this.send(0, '', '')

  private async send(number: number, label: string, own: string) {
    if (!this.state.ready || this.state.step !== 'open') return
    this.set({ step: 'sending', chosen: number, problem: null })
    try {
      const { outcome, reason } = await answerChatPlan(this.sessionId, { plan: this.plan, number, label, own, reading: readings.get(this.sessionId) ?? '' })
      if (outcome === 'refused') this.set({ step: 'open', chosen: null, problem: REFUSALS[reason ?? 'unchecked'] ?? NOT_READY })
      else if (outcome === 'delivered') this.set({ step: 'sent' })
      else this.doubt(own)
    } catch (error) {
      // Below 500 nothing was tried. Otherwise nobody knows.
      if (error instanceof APIError && error.status < 500) this.set({ step: 'open', chosen: null, problem: errorMessage(error) })
      else this.doubt(own)
    }
  }

  private doubt(own: string) {
    this.set({ step: 'unsure', sentBefore: this.state.sentBefore || own !== '' })
  }
}

/** The one of each session's latest plan. */
const forms = new Map<string, { plan: string; form: PlanForm }>()

/** planFormOf is the form for a plan. What the user wrote about the plan before it stays in the
 *  field, for them to send or not. */
export function planFormOf(sessionId: string, plan: string): PlanForm {
  const last = forms.get(sessionId)
  if (last?.plan === plan) return last.form
  const before = last?.form.get()
  const unsent = before && before.step !== 'sent' && before.step !== 'sending' ? before.own : ''
  const form = new PlanForm(sessionId, plan, unsent, unsent !== '' && before!.sentBefore)
  forms.set(sessionId, { plan, form })
  return form
}

/** useAgentPlan reads the plan that the agent asks about, null while it is not known yet. While
 *  an answer is on its way, that plan stays. */
export function useAgentPlan(sessionId: string, active: boolean): ChatPlan | null {
  const [plan, setPlan] = useState<ChatPlan | null>(null)
  useEffect(() => {
    if (!active) return
    let closed = false
    let timer: ReturnType<typeof setTimeout> | undefined
    let shown: ChatPlan | null = null
    let missed = 0
    const read = async () => {
      let next: ChatPlan
      try {
        next = await getChatPlan(sessionId)
      } catch {
        return // what was read before still says what it is about, and the daemon checks every answer
      }
      if (closed) return
      missed = next.id ? 0 : missed + 1
      // The agent may just be drawing its screen anew.
      if (shown?.id && !next.id && (missed < 2 || planFormOf(sessionId, shown.id).get().step !== 'open')) return
      readings.set(sessionId, next.reading)
      if (shown && JSON.stringify({ ...shown, reading: '' }) === JSON.stringify({ ...next, reading: '' })) return
      shown = next
      setPlan(next)
    }
    const poll = async () => {
      if (document.visibilityState === 'visible') await read()
      if (!closed) timer = setTimeout(() => void poll(), PLAN_MS)
    }
    void poll()
    return () => {
      closed = true
      clearTimeout(timer)
      setPlan(null)
    }
  }, [sessionId, active])
  return plan
}
