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

  /** Whether something was typed that is not saved, or is still on its way. */
  hasUnsaved = () => [...this.drafts.values()].some(({ text, first, error, busy }) => busy || error !== '' || text.trim() !== first.trim())

  private isWriting = false
  /** Whether the open ticket has other text that is not saved, such as a comment. */
  hasText = () => this.isWriting
  setText = (isWriting: boolean) => {
    this.isWriting = isWriting
    this.tell()
  }

  private leavings = 0
  /** Whether the page waits for the lines before it is left. */
  isLeaving = () => this.leavings > 0
  /** Waits until no line is on its way, at most this long after the last moment that *isAsking*. */
  settled = async (limit: number, isAsking: () => boolean) => {
    this.leavings++
    this.tell()
    do await this.quiet(limit)
    while (isAsking())
    this.leavings--
    this.tell()
  }

  private quiet = (limit: number) =>
    new Promise<void>((resolve) => {
      const end = () => {
        clearTimeout(timer)
        leave()
        resolve()
      }
      const look = () => [...this.drafts.values()].some(({ busy }) => busy) || end()
      const timer = setTimeout(end, limit)
      const leave = this.subscribe(look)
      look()
    })

  private tell() {
    this.listeners.forEach((told) => told())
  }

  of(board: string, ticket: string): LineKeeper {
    const at = (field: string) => JSON.stringify([board, ticket, field])
    return {
      get: (field) => this.drafts.get(at(field)),
      set: (field, draft) => {
        if (draft) this.drafts.set(at(field), draft)
        else this.drafts.delete(at(field))
        this.tell()
      },
      subscribe: this.subscribe,
    }
  }
}
