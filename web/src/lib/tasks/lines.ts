import type { BoardAt, TaskChange } from '@/api/tasks'

/** A line being written: the change as it stood when that began, and why it was not saved. */
export interface LineDraft {
  change: TaskChange
  text: string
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

  of({ project, id }: BoardAt, ticket: string): LineKeeper {
    const at = (field: string) => JSON.stringify([project, id, ticket, field])
    return {
      get: (field) => this.drafts.get(at(field)),
      set: (field, draft) => {
        if (draft) this.drafts.set(at(field), draft)
        else this.drafts.delete(at(field))
        this.listeners.forEach((told) => told())
      },
      subscribe: (told) => {
        this.listeners.add(told)
        return () => this.listeners.delete(told)
      },
    }
  }
}
