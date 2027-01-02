import '@tanstack/history'
import type { RemoteWay } from '@/api/remote'

declare module '@tanstack/history' {
  interface HistoryState {
    /** The list of sessions is the entry before this one. */
    fromList?: boolean
    /** A local Back replaces this pane's entry without stepping the browser's shared history. */
    paneBack?: string
    /** The way of remote access whose steps the Settings open with, once. */
    remoteWay?: RemoteWay
  }
}
