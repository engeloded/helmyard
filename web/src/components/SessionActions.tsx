import { MoreHorizontal } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import type { Session } from '@/api/types'
import { editorPagePath } from '@/lib/editor'
import { openInNewWindow, useNewWindows } from '@/lib/newWindow'
import { serverOf } from '@/lib/serverRef'
import { useShell } from '@/routes/shellContext'
import { Tip } from '@/components/ui/tip'

export interface SessionActionHandlers {
  onResume: () => void
  onAttach: () => void
  onKill: () => void
  onDelete: () => void
}

export const hasLiveTerminal = (s: Pick<Session, 'tmux_session' | 'state'>) => Boolean(s.tmux_session) && s.state === 'running'

/** SessionActions is the row of buttons of one session. */
export function SessionActions({ session, onResume, onAttach, onKill, onDelete }: SessionActionHandlers & { session: Session }) {
  if (session.state === 'stopping') return null
  const isDead = session.state === 'dead'
  return (
    <div className="flex flex-wrap gap-1">
      {session.resumable && (
        <Button size="sm" variant={isDead ? 'default' : 'ghost'} className="min-tap-44 h-8 px-3 text-xs" onClick={onResume} title="Resume session">
          Resume
        </Button>
      )}
      {hasLiveTerminal(session) && (
        <Button size="sm" variant="ghost" className="min-tap-44 h-8 px-3 text-xs" onClick={onAttach} title="Attach (copy tmux command)">
          Attach
        </Button>
      )}
      {isDead && (
        <Button size="sm" variant="ghost" className="min-tap-44 h-8 px-3 text-xs text-destructive-text" onClick={onDelete} title="Delete session">
          Delete
        </Button>
      )}
      {/* Also for a pending session: killing it is the only way out for a start that got stuck. */}
      {!isDead && (
        <Button size="sm" variant="ghost" className="min-tap-44 h-8 px-3 text-xs text-muted-foreground" onClick={onKill} title="Kill session">
          Kill
        </Button>
      )}
    </div>
  )
}

/** What the menu of a session has. */
export function useSessionItems(session: Session, { onAttach, onKill, onDelete }: Omit<SessionActionHandlers, 'onResume'>) {
  const windows = useNewWindows()
  const editor = useShell().healthz?.editor?.installed && !serverOf(session.id)
  const isDead = session.state === 'dead'
  return [
    { label: 'Open in new window', act: () => openInNewWindow(`/sessions/${encodeURIComponent(session.id)}`), shown: windows },
    { label: 'Open editor in new window', act: () => openInNewWindow(editorPagePath(session.cwd, session.id)), shown: windows && editor },
    { label: 'Attach', act: onAttach, shown: hasLiveTerminal(session) },
    { label: 'Kill', act: onKill, shown: !isDead },
    { label: 'Delete', act: onDelete, shown: isDead },
  ].filter((item) => item.shown)
}

/** SessionMenu is the same on a pane of a list. What an ended session is there for stays in view, and
 *  the rest is in a menu. It lies above the link that covers the pane. */
export function SessionMenu({ session, name, onResume, onAttach, onKill, onDelete }: SessionActionHandlers & { session: Session; name: string }) {
  const others = useSessionItems(session, { onAttach, onKill, onDelete })
  if (session.state === 'stopping') return null
  return (
    <span className="relative z-[1] -mr-2 flex items-center">
      {session.resumable && (
        <Button size="sm" variant="outline" className="h-8 px-3 text-xs" onClick={onResume}>
          Resume
        </Button>
      )}
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Tip label={`Actions for ${name}`}>
            <Button size="sm" variant="ghost" className="h-8 w-8 p-0" aria-label={`Actions for ${name}`}>
              <MoreHorizontal aria-hidden="true" className="h-4 w-4" />
            </Button>
          </Tip>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {others.map(({ label, act }) => (
            <DropdownMenuItem key={label} className={label === 'Delete' ? 'min-tap-44 text-destructive-text' : 'min-tap-44'} onSelect={act}>
              {label}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    </span>
  )
}
