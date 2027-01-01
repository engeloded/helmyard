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
   *  question was not there to answer any more. */
  outcome: 'changed' | 'kept' | 'unconfirmed' | 'open' | 'refused' | 'asks' | 'gone'
  /** What the agent asks, in its own words, with `asks`. */
  question?: { title: string; text: string[] }
  /** Why nothing was typed. */
  reason?: ChatRefusal
  /** What the agent has after the change, absent when that is not known. */
  effort?: string
}
