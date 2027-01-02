/** A folder that is offered where one is asked for. */
export interface FolderChoice {
  path: string
  last_used?: string
  project?: string
  worktree?: boolean
  home?: boolean
  /** Its file system did not answer, so it may be gone. */
  unanswered?: boolean
  /** From an older server, which says only the path. */
  bare?: boolean
}
