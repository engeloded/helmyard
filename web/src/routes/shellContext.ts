import { createContext, useContext } from 'react'
import type { useBrowserRuntime } from '@/hooks/useBrowserRuntime'
import type { ServerStatus } from '../api/servers'
import type { Snapshot, Healthz } from '../api/types'
import type { DaemonStatus } from '../hooks/useDaemonLiveness'
import type { InstallPromptState } from '../lib/useInstallPrompt'

// What the shell owns (daemon liveness and the live snapshot) reaches the pages through this
// context, so that they do not read it again.

export interface ToastFn {
  (msg: {
    title: string
    description?: string
    variant?: 'default' | 'destructive' | 'warning'
    action?: { label: string; onClick: () => void }
    link?: { label: string; href: string }
    decline?: string
    onDismiss?: () => void
    sticky?: boolean
    key?: string
  }): void
}

export interface ShellState {
  // Daemon liveness (drives the header badge + down overlay).
  daemonStatus: DaemonStatus
  healthz: Healthz | null
  browser?: ReturnType<typeof useBrowserRuntime>
  lastContactAgo: number | null
  // The live snapshot: sessions, waits and groups, of this server and of those it is connected to.
  snapshot: Snapshot | null
  /** The other servers, absent until they are known, and what this one is called beside them. */
  servers?: ServerStatus[]
  selfName?: string
  refreshServers?: () => void
  /** Asks a server again that did not answer. */
  retryServer?: (server: string) => void
  loading: boolean
  error: string | null
  usingPoll: boolean
  /** What stands around a live terminal: the whole page; on a touch screen, one line with the name;
   *  or nothing, where a phone is held sideways or its keyboard is open under the terminal. */
  aroundTerminal: 'page' | 'name' | 'nothing'
  /** The window has tabs and panes, and the pages are in those. */
  hasTabs?: boolean
  installPrompt?: InstallPromptState
  // Toast surface — pages call this for user-facing messages.
  toast: ToastFn
  /** Opens the command palette. */
  openPalette: () => void
  /** Opens the past conversations of the agents, to resume one. */
  openResume: () => void
}

export const ShellContext = createContext<ShellState | null>(null)

export function useShell(): ShellState {
  const ctx = useContext(ShellContext)
  if (!ctx) {
    throw new Error('useShell must be used inside <RootLayout>')
  }
  return ctx
}
