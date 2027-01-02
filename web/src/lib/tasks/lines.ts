import type { BoardAt, TaskChange } from '@/api/tasks'
import type { Typed } from './origins'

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

  /** Whether something was typed that is not saved, or is still on its way. */
  hasUnsaved = () => [...this.drafts.values()].some(({ text, first, error, busy }) => busy || error !== '' || text.trim() !== first.trim())

  /** What was typed and is not saved, for lib/tasks/origins. */
  typed = (): Typed[] =>
    [...this.drafts].flatMap(([at, { text, first, error, busy }]) => {
      const [project, , ticket, field] = JSON.parse(at) as string[]
      return busy || error !== '' || text.trim() !== first.trim() ? [{ project, label: `${ticket}, ${field}`, text }] : []
    })

  /** How often the lines of a project were dropped. */
  private drops = new Map<string, number>()
  /** Forgets the lines of a project. One that is still on its way does not come back with its answer. */
  drop = (project: string) => {
    this.drops.set(project, (this.drops.get(project) ?? 0) + 1)
    for (const at of [...this.drafts.keys()]) if ((JSON.parse(at) as string[])[0] === project) this.drafts.delete(at)
    this.tell()
  }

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
  /** Waits until no line is on its way. It gives up after *limit* in which no question *isAsking*. */
  settled = (limit: number, isAsking: () => boolean) =>
    new Promise<void>((resolve) => {
      let timer: ReturnType<typeof setTimeout>
      const end = () => {
        clearTimeout(timer)
        stop()
        this.leavings--
        this.tell()
        resolve()
      }
      const wait = () => void (timer = setTimeout(() => (isAsking() ? wait() : end()), limit))
      this.leavings++
      this.tell()
      const stop = this.subscribe(() => this.isBusy() || end())
      wait()
      if (!this.isBusy()) end()
    })

  private isBusy = () => [...this.drafts.values()].some(({ busy }) => busy)

  private tell() {
    this.listeners.forEach((told) => told())
  }

  of({ project, id }: BoardAt, ticket: string): LineKeeper {
    const at = (field: string) => JSON.stringify([project, id, ticket, field])
    const began = this.drops.get(project)
    return {
      get: (field) => this.drafts.get(at(field)),
      set: (field, draft) => {
        if (this.drops.get(project) !== began) return
        if (draft) this.drafts.set(at(field), draft)
        else this.drafts.delete(at(field))
        this.tell()
      },
      subscribe: this.subscribe,
    }
  }
}
