import type { ChatRefusal } from '@/api/types'
import type { Notice } from './chatOutbox'

const REFUSALS: Record<ChatRefusal, string> = {
  'not-found': 'SessionBay cannot type into this session. Write in Terminal.',
  dead: 'The session has ended.',
  busy: 'The message box of the agent is not on its screen, or another message is on its way. Your message is still here.',
  question: 'The agent asks you something. Answer that first. Your message is still here.',
  draft: 'The message box in Terminal holds text that was not sent. Send or delete it there first. Your message is still here.',
  subagent: 'Terminal shows a subagent. Go back to the main agent there, then send.',
  'side-pane': 'Terminal is in the pane beside the conversation. Leave it there, then send.',
  'not-submitted': 'SessionBay could not finish putting the message into the agent’s input box. Your message was not sent.',
  command: 'The agent does not know this command. To send it as a message, begin with something other than "/".',
  terminal: 'This command ends the session or is about the terminal itself, so Chat does not send it. Use it in Terminal.',
  unsure: 'This leaves the conversation, or starts something beside it.',
  default: 'This also counts for new sessions, not only for this one.',
  model: 'Typed as a command, this would count for new sessions too. Use the model button beside the message box.',
  address: 'This is not where the sign-in ends.',
  stays: 'The page in Terminal did not close.',
  unanswered: 'The agent’s question is still there after its answer.',
  unseen: 'The agent has not shown what the last key did.',
  queue: 'SessionBay cannot read the queued messages in full. Change them in Terminal.',
  answered: 'The agent’s dialog has its answer already.',
  changed: 'This is not the plan that waits now: it was changed, or the agent has begun with it. Read it again.',
  unkept: 'SessionBay cannot store what the agent would give back, so nothing was done. Take the queued messages back in Terminal.',
  unchecked: 'SessionBay could not check whether the agent is ready. Your message is still here.',
  'shell-busy': 'The agent works, or another command runs. Nothing ran. Your text is still here, and you can run it when that is done.',
  'shell-waiting': 'Another command waits already. Your text is still here, and you can run it when that is done.',
  'shell-menu': 'The message box is not on the agent’s screen. Close the menu that is open there, or make a very low terminal larger. Your text is still here.',
  'shell-dropped': 'Your command did not run: the session or SessionBay ended before its turn came. Your text is still here.',
  'shell-cancelled': 'Your command did not run. Your text is still here.',
  'shell-unread': 'Nothing ran: SessionBay could not read the whole line back from the agent’s message box. Make it shorter, or run it in Terminal. Your text is still here.',
  'shell-left': 'Nothing ran, but the message box in Terminal may still hold the line. Delete it there before you go on. Your text is still here.',
  'shell-mode': 'The message box in Terminal is in shell mode, where a message would run as a command. Leave that there with Backspace, then send. Your message is still here.',
  unfound: 'SessionBay did not find this message on the agent’s screen, or could not tell it from another one there. Nothing was changed, and your text is still here. You can go back in Terminal.',
}

export function refusalOf(reason: ChatRefusal | undefined, detail?: string): Notice {
  if (reason === 'not-submitted' && detail) {
    const punctuation = /[.!?]$/.test(detail) ? '' : '.'
    return { text: `${detail}${punctuation} Your message was not sent.` }
  }
  return { text: REFUSALS[reason ?? 'unchecked'], inTerminal: reason === 'subagent' || reason === 'side-pane' || reason === 'terminal' || reason?.startsWith('shell-') && reason !== 'shell-busy' }
}
