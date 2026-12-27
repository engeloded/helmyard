import type { BellAsks } from '@/api/types'

/** Where a wait is answered: Chat has the questions, unless only the terminal takes the answer.
 *  An agent that waits for a message is looked at as the user last chose. */
export const answerView = ({ asks, in_terminal }: { asks: BellAsks; in_terminal?: boolean }): { view?: 'chat' } =>
  asks !== 'message' && asks !== 'limit' && !in_terminal ? { view: 'chat' } : {}
