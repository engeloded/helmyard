import { answerChatQuestion, declineChatQuestion } from '@/api/client'
import { APIError, type ChatAnswer, type ChatQuestion, type ChatQuestionRef, type ChatRefusal, type ChatSent } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'
import { randomId } from '@/lib/pageUse'

/** The daemon refuses longer ones (maxAnswerRunes). */
export const MAX_ANSWER = 2000

/** A dialog takes digits, and has a line more for the user's own words. */
export const canType = (questions: ChatQuestion[]) => questions.every((q) => (q.options?.length ?? 0) < 9)

export interface Draft {
  choices: number[]
  own: string
  ownChosen: boolean
}

export interface AnswerState {
  drafts: Draft[]
  step: 'open' | 'sending' | 'sent' | 'unsure'
  /** The user gives no answer. */
  declined: boolean
  problem: string | null
}

const REFUSALS: Partial<Record<ChatRefusal, string>> = {
  'not-found': 'SessionBay cannot type into this session. Answer in Terminal.',
  dead: 'The session has ended.',
  busy: 'Somebody types in Terminal, or something else is on its way to this session, so nothing was sent. Try again in a moment.',
  question: 'This question is not on the agent’s screen now, so nothing was sent. Look in Terminal.',
  subagent: 'Terminal shows a subagent. Go back to the main agent there, then answer.',
  'side-pane': 'Terminal is in the pane beside the conversation. Leave it there, then answer.',
  draft: 'The message box in Terminal holds text that was not sent. Send or delete it there first.',
}
const NOT_READY = 'The agent could not take it now, so nothing was sent. Try again.'

export const isComplete = ({ choices, own, ownChosen }: Draft) => (ownChosen ? own.trim() !== '' : choices.length > 0)

/** AnswerForm is what the user answers to one call of the agent. It outlives the page's
 *  components, so that a look at the terminal loses nothing. */
export class AnswerForm {
  private state: AnswerState
  private listeners = new Set<() => void>()

  constructor(
    private readonly sessionId: string,
    private readonly ref: ChatQuestionRef,
    private readonly questions: ChatQuestion[],
  ) {
    this.state = { drafts: questions.map((q) => ({ choices: [], own: '', ownChosen: !q.options?.length })), step: 'open', declined: false, problem: null }
  }

  readonly get = () => this.state

  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => void this.listeners.delete(listener)
  }

  private set(change: Partial<AnswerState>) {
    this.state = { ...this.state, ...change }
    this.listeners.forEach((listener) => listener())
  }

  private edit(question: number, change: (draft: Draft) => Partial<Draft>) {
    this.set({ drafts: this.state.drafts.map((d, i) => (i === question ? { ...d, ...change(d) } : d)), problem: null })
  }

  /** Takes a choice, or gives it back where several can be chosen. */
  readonly choose = (question: number, option: number) =>
    this.edit(question, ({ choices }) =>
      this.questions[question].multi
        ? { choices: choices.includes(option) ? choices.filter((c) => c !== option) : [...choices, option].sort((a, b) => a - b) }
        : { choices: [option], ownChosen: false },
    )

  readonly chooseOwn = (question: number) =>
    this.edit(question, ({ ownChosen }) => (this.questions[question].multi ? { ownChosen: !ownChosen } : { choices: [], ownChosen: true }))

  readonly write = (question: number, own: string) => this.edit(question, () => ({ own }))

  readonly reopen = () => this.set({ step: 'open', declined: false, problem: null })

  readonly send = () => {
    const { drafts } = this.state
    if (!drafts.every(isComplete)) return Promise.resolve()
    const answers: ChatAnswer[] = drafts.map(({ choices, own, ownChosen }) => ({ choices, own: ownChosen ? own.trim() : '' }))
    return this.give(false, () => answerChatQuestion(this.sessionId, randomId(), this.ref, answers))
  }

  readonly decline = () => this.give(true, () => declineChatQuestion(this.sessionId, randomId(), this.ref))

  private async give(declined: boolean, request: () => Promise<ChatSent>) {
    if (this.state.step !== 'open') return
    this.set({ step: 'sending', declined, problem: null })
    try {
      const { outcome, reason } = await request()
      if (outcome === 'refused') this.set({ step: 'open', problem: REFUSALS[reason ?? 'unchecked'] ?? NOT_READY })
      else this.set({ step: outcome === 'delivered' ? 'sent' : 'unsure' })
    } catch (error) {
      // Below 500 nothing was tried. Otherwise nobody knows.
      if (error instanceof APIError && error.status < 500) this.set({ step: 'open', problem: errorMessage(error) })
      else this.set({ step: 'unsure' })
    }
  }
}

const forms = new Map<string, AnswerForm>()

export function answerFormOf(sessionId: string, ref: ChatQuestionRef, questions: ChatQuestion[]): AnswerForm {
  const key = [sessionId, ref.conversation, ref.entry].join('/')
  const form = forms.get(key) ?? new AnswerForm(sessionId, ref, questions)
  forms.set(key, form)
  return form
}
