import type { TaskChange } from '@/api/tasks'

/** A line being written: the change as it stood when that began, and why it was not saved. */
export interface LineDraft {
  change: TaskChange
  text: string
  /** What it was before. */
  first: string
  error: string
  /** It is on its way: nothing else is written in it until the answer is there. */
  busy?: boolean
}

/** The lines of one ticket, by field. */
export interface LineKeeper {
  get: (field: string) => LineDraft | undefined
  set: (field: string, draft: LineDraft | null) => void
  subscribe: (told: () => void) => () => void
}

/** Keeps the lines that are being written or were not saved, of all tickets. They outlive the
 *  panel, so that a ticket that is opened again shows what became of them. */
export class LineStore {
  private drafts = new Map<string, LineDraft>()
  private listeners = new Set<() => void>()

  subscribe = (told: () => void) => {
    this.listeners.add(told)
    return () => void this.listeners.delete(told)
  }

  /** Whether something was typed that is not saved. What is on its way is not counted: it arrives
   *  without the page too. */
  hasUnsaved = () => [...this.drafts.values()].some(({ text, first, error, busy }) => !busy && (error !== '' || text.trim() !== first.trim()))

  of(board: string, ticket: string): LineKeeper {
    const at = (field: string) => JSON.stringify([board, ticket, field])
    return {
      get: (field) => this.drafts.get(at(field)),
      set: (field, draft) => {
        if (draft) this.drafts.set(at(field), draft)
        else this.drafts.delete(at(field))
        this.listeners.forEach((told) => told())
      },
      subscribe: this.subscribe,
    }
  }
}
