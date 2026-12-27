/** What GET /api/editor says of VS Code on the daemon's machine. */
export type EditorSetup =
  | { supported: false }
  | {
      supported: true
      installed: boolean
      running: boolean
      /** What is installed, "" for nothing. */
      version: string
      /** What an install would bring. */
      offered: string
      /** The address of Microsoft's license, and whether the one of the offered version was accepted. */
      license: string
      accepted: boolean
      job: EditorJob | null
    }

/** The install or removal that was asked for last. It goes on when the page is left. */
export interface EditorJob {
  action: 'install' | 'uninstall'
  running: boolean
  steps: string[]
  error?: string
}
