import type { BoardAt, TaskChange } from '@/api/tasks'

/** A line being written: the change as it stood when that began, and why it was not saved. */
export interface LineDraft {
  change: TaskChange
  text: string
  /** What stood there when the writing began. */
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

  /** What would be lost by leaving the page: a line on its way, or one that is not saved. */
  open = (): 'busy' | 'unsaved' | null => {
    const all = [...this.drafts.values()]
    if (all.some((draft) => draft.busy)) return 'busy'
    return all.some((draft) => draft.error || draft.text.trim() !== draft.first.trim()) ? 'unsaved' : null
  }

  of({ project, id }: BoardAt, ticket: string): LineKeeper {
    const at = (field: string) => JSON.stringify([project, id, ticket, field])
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
