import type { ChatRefusal } from './types'

/** What the agent asks about a model chosen in Chat, in its own words. It waits for the answer. */
export interface ModelQuestion {
  model: string
  effort?: string
  title: string
  text: string[]
}

export interface ModelChosen {
  /** `asks`: the agent asks before it takes the choice, and waits for the answer. `gone`: its
   *  question was not there to answer any more. `unopened`: the agent did not open its menu, and
   *  its message box is as before. `typed`: the command for the menu was not sent, and can still be
   *  in the message box. */
  outcome: 'unopened' | 'typed' | 'changed' | 'kept' | 'unconfirmed' | 'open' | 'refused' | 'asks' | 'gone'
  /** What the agent asks, in its own words, with `asks`. */
  question?: { title: string; text: string[] }
  /** Why nothing was typed. */
  reason?: ChatRefusal
  /** What the agent has after the change, absent when that is not known. */
  effort?: string
}
