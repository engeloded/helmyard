import type { ChatAsk } from '@/api/client'
import type { ChatQueueResult, ChatRefusal, ChatStopped } from '@/api/types'
import type { Apart, Notice } from './chatOutbox'
import { refusalOf } from './chatRefusal'

// What Chat says of what became of something it sent.

const APART = {
  comment: { lost: 'Your comment did not arrive. You can send it again.', unknown: 'It is not known whether the agent has your comment. Look in Terminal before you send it again.', refused: ' Your comment was not sent.' },
  start: { lost: 'Start did not reach the agent. You can start the plan again.', unknown: 'It is not known whether the agent has begun with the plan. Look in Terminal before you start it again.', refused: ' The plan was not started.' },
}
export const wordsFor = (apart: Apart) => ('start' in apart ? APART.start : APART.comment)

/** The user can still send these, but not in the place of an earlier message. */
export const TO_CONFIRM: (ChatRefusal | undefined)[] = ['unsure', 'default']

export function refusalOfEdit(reason: ChatRefusal | undefined): Notice {
  const refusal = refusalOf(reason)
  if (!TO_CONFIRM.includes(reason)) return refusal
  return { ...refusal, text: `${refusal.text} It cannot take the place of an earlier message, so nothing was changed. Cancel the edit and send it as a new one.` }
}

export function refusalApart(apart: Apart, reason: ChatRefusal | undefined): Notice {
  const refusal = refusalOf(reason)
  return { ...refusal, text: refusal.text.replace(' Your message is still here.', wordsFor(apart).refused) }
}

const QUEUE_REFUSALS: Partial<Record<ChatRefusal, string>> = {
  busy: 'The message box of the agent is not on its screen, or another message is on its way. Try again.',
  draft: 'The message box in Terminal holds text that was not sent. Send or delete it there first.',
  unchecked: 'SessionBay could not check whether the agent is ready. Nothing was changed.',
  'side-pane': 'Terminal is in the pane beside the conversation. Leave it there, then try again.',
}
const STOP_REFUSALS: Partial<Record<ChatRefusal, string>> = {
  unkept: 'The agent was not stopped: SessionBay cannot store the queued messages that it would give back. Take them back in Terminal, then stop it.',
  busy: 'The agent was not stopped: a message is on its way, or something else is on its screen. Try again, or look in Terminal.',
  draft: 'The agent was not stopped: the message box in Terminal holds text, or the agent asks something there. Look in Terminal.',
  subagent: 'Terminal shows a subagent, so the agent was not stopped. Go back to the main agent there, then stop it.',
  'side-pane': 'Terminal is in the pane beside the conversation, so the agent was not stopped. Leave the pane there, then stop it.',
  question: 'The agent asks you something. Answer it, or stop the agent in Terminal.',
}

export type Result = ChatStopped | ChatQueueResult

/** What the user has to know of a result, null when all is as they asked. */
export function noticeOf(ask: ChatAsk, { outcome, reason, returned, left, lost }: Result): Notice | null {
  const back = returned.length > 0 && `${returned.length > 1 ? 'Your messages are' : 'Your message is'} back here`
  if (lost) return { text: back ? `SessionBay does not know whether the agent has read this. ${back}. Look in Terminal before you send again.` : 'SessionBay does not know what came of this. Look in Terminal.' }
  if (outcome === 'refused') {
    const refusal = refusalOf(reason)
    const text = (ask === 'stop' ? STOP_REFUSALS : QUEUE_REFUSALS)[reason ?? 'unchecked'] ?? refusal.text
    return { ...refusal, text: back ? `${text} ${back}.` : text }
  }
  if (left) return { text: `${back ? `${back}, but some` : 'Some'} text is still in the message box in Terminal. Send or delete it there.` }
  if (outcome === 'unconfirmed') {
    const goesOn = ask === 'stop'
    const text = goesOn ? 'The agent was asked to stop, but goes on. Look in Terminal.' : 'It is not known whether the agent has read this. Look in Terminal.'
    return { text: back ? `${text} ${back}.` : text, goesOn }
  }
  if (back) return { text: `The agent had not read this. ${back}.`, calm: true }
  return ask === 'back' ? { text: 'The agent has read this already.', calm: true } : null
}
