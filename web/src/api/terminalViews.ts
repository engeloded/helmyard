import { PAGE_ID } from '@/lib/pageUse'
import { call, sessionPath, TERMINAL_CHECK_TIMEOUT_MS } from './client'
import type { TerminalView } from './types'

/** The views that the SessionBay of a session can give, the one it prefers first. It rejects as
 *  checkTerminal does. One that names none, as every older one, has tmux's only. */
export async function getTerminalViews(id: string): Promise<TerminalView[]> {
  const response = await call(`${sessionPath(id)}/terminal/check?viewer=${PAGE_ID}`, { signal: AbortSignal.timeout(TERMINAL_CHECK_TIMEOUT_MS) })
  const { views } = (await response.json()) as { views?: unknown }
  const known = Array.isArray(views) ? views.filter((view): view is TerminalView => view === 'own' || view === 'tmux') : []
  return known.length > 0 ? known : ['tmux']
}
