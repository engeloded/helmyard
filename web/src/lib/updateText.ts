import type { UpdateJob } from '@/api/update'

/** What the user approves with an update. */
export const RESTARTS = 'Helmyard restarts for the update. Your sessions keep running.'

/** How far an update is, or how it ended. */
export function updateTitle({ phase, from, to }: Pick<UpdateJob, 'phase' | 'from' | 'to'>): string {
  switch (phase) {
    case 'downloading':
      return `Downloading Helmyard ${to}…`
    case 'installing':
      return `Installing Helmyard ${to}…`
    case 'going_back':
      return `Going back to Helmyard ${from}…`
    case 'done':
      return `Helmyard was updated to ${to}`
    case 'went_back':
      return `Helmyard ${to} did not work, so ${from} runs again`
    case 'failed':
      return `Helmyard was not updated to ${to}`
  }
}
