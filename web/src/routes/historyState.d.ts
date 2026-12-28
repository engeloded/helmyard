import '@tanstack/history'
import type { RemoteWay } from '@/api/remote'

declare module '@tanstack/history' {
  interface HistoryState {
    /** The list of sessions is the entry before this one. */
    fromList?: boolean
    /** The way of remote access whose steps the Settings open with, once. */
    remoteWay?: RemoteWay
  }
}
