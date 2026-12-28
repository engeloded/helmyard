import '@tanstack/history'

declare module '@tanstack/history' {
  interface HistoryState {
    /** The list of sessions is the entry before this one. */
    fromList?: boolean
  }
}
