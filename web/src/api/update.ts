/** What the daemon knows of newer releases of itself. */
export interface UpdateStatus {
  current: string
  /** Whether it looks for new releases by itself. */
  check: boolean
  /** A newer release, and the page with its notes. */
  offer?: { version: string; notes: string }
  /** What to do where SessionBay cannot update itself. */
  by_hand?: string
  checked_at?: string
  error?: string
  /** The update that was begun last. */
  job?: UpdateJob
}

export interface UpdateJob {
  from: string
  to: string
  phase: 'downloading' | 'installing' | 'going_back' | 'done' | 'went_back' | 'failed'
  error?: string
  started_at: string
  running: boolean
}
