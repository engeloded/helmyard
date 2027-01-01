import type { UpdateJob } from '@/api/update'

/** What the user approves with an update. */
export const RESTARTS = 'SessionBay restarts for the update. Your sessions keep running.'

/** How far an update is, or how it ended. */
export function updateTitle({ phase, from, to }: Pick<UpdateJob, 'phase' | 'from' | 'to'>): string {
  switch (phase) {
    case 'downloading':
      return `Downloading SessionBay ${to}…`
    case 'installing':
      return `Installing SessionBay ${to}…`
    case 'going_back':
      return `Going back to SessionBay ${from}…`
    case 'done':
      return `SessionBay was updated to ${to}`
    case 'went_back':
      return `SessionBay ${to} did not work, so ${from} runs again`
    case 'failed':
      return `SessionBay was not updated to ${to}`
  }
}
