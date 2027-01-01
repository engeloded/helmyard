import { MoreHorizontal } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { markUnread } from '@/api/seen'
import type { Session } from '@/api/types'
import { KeepButton } from '@/components/TemporaryBadge'
import { OpenInItems } from '@/components/workspace/OpenIn'
import { useAway } from '@/hooks/useAway'
import { editorPagePath } from '@/lib/editor'
import { openInNewWindow, useNewWindows } from '@/lib/newWindow'
import { serverOf } from '@/lib/serverRef'
import { viewOf, waitFor } from '@/lib/sessionState'
import { sessionHref } from '@/lib/workspace/address'
import { useShell } from '@/routes/shellContext'
import { Tip } from '@/components/ui/tip'

export interface SessionActionHandlers {
  onResume: () => void
  onAttach: () => void
  onEnd: () => void
  onDelete: () => void
  onRename: (returnFocus?: HTMLElement | null) => void
  onRestart: (returnFocus?: HTMLElement | null) => void
  onMove: (returnFocus?: HTMLElement | null) => void
}

export const hasLiveTerminal = (s: Pick<Session, 'tmux_session' | 'state'>) => Boolean(s.tmux_session) && s.state === 'running'

/** SessionActions is the row of buttons of one session. */
export function SessionActions({ session, onResume, onAttach, onEnd, onDelete, onRestart, onKept }: Omit<SessionActionHandlers, 'onRename' | 'onMove'> & { session: Session; onKept: () => void }) {
  if (session.state === 'stopping') return null
  const isDead = session.state === 'dead'
  return (
    <div className="flex flex-wrap gap-1">
      {session.resumable && (
        <Button size="sm" variant={isDead ? 'default' : 'ghost'} className="min-tap-44 h-8 px-3 text-xs" onClick={onResume} title="Resume session">
          Resume
        </Button>
      )}
      {isDead && (
        <Button size="sm" variant="ghost" className="min-tap-44 h-8 px-3 text-xs text-destructive-text" onClick={onDelete} title="Delete session">
          Delete
        </Button>
      )}
      {session.restart_run_id && (
        <Button size="sm" variant="ghost" className="min-tap-44 h-8 px-3 text-xs" onClick={() => onRestart()}>
          Restart
        </Button>
      )}
      {/* Also for a pending session: ending it is the only way out for a start that got stuck. */}
      {!isDead && (
        <Button size="sm" variant="ghost" className="min-tap-44 h-8 px-3 text-xs" onClick={onEnd} title="End session">
          End session
        </Button>
      )}
      {session.temporary && !isDead && (
        <KeepButton id={session.id} onKept={onKept} />
      )}
      {hasLiveTerminal(session) && (
        <Button size="sm" variant="ghost" className="min-tap-44 h-8 px-3 text-xs" onClick={onAttach} title="Get the command to attach from your own terminal">
          tmux command
        </Button>
      )}
    </div>
  )
}

/** What the menu of a session has, but for the places where it can open. */
function useSessionItems(session: Session, { onAttach, onEnd, onDelete, onRename, onRestart, onMove }: Omit<SessionActionHandlers, 'onResume'>) {
  const windows = useNewWindows()
  const { healthz, snapshot, toast } = useShell()
  const editor = healthz?.editor?.installed && !serverOf(session.id)
  const away = useAway()(session.id)
  const live = snapshot?.sessions.find(({ id }) => id === session.id)
  const key = live && viewOf(live, waitFor(snapshot, session.id), away) === 'idle' ? live.seen_end_key : undefined
  const unread = () => {
    if (key) void markUnread(session.id, key).catch((error: unknown) => {
      toast({ title: 'Could not mark unread', description: error instanceof Error ? error.message : undefined, variant: 'destructive' })
    })
  }
  const isDead = session.state === 'dead'
  return [
    { label: 'Open editor in new window', act: () => openInNewWindow(editorPagePath(session.cwd, session.id)), shown: windows && editor },
    { label: 'Attach', act: onAttach, shown: hasLiveTerminal(session) },
    { label: 'Mark unread', act: unread, shown: !!key },
    { label: 'Rename', act: onRename, shown: true },
    { label: 'Move to group...', act: onMove, shown: !isDead },
    { label: 'Restart', act: onRestart, shown: Boolean(session.restart_run_id) },
    { label: 'End session', act: onEnd, shown: !isDead },
    { label: 'Delete', act: onDelete, shown: isDead },
  ].filter((item) => item.shown)
}

interface SessionMenuItemsProps extends Omit<SessionActionHandlers, 'onResume'> {
  session: Session
  returnFocus?: HTMLElement | null
  /** Only where no button says it. */
  onResume?: () => void
  /** Where the row leads, when that is more than the session. */
  href?: string
}

/** SessionMenuItems is the menu of a session: where to open it, and what can be done with it. */
export function SessionMenuItems({ session, href = sessionHref(session.id), onResume, onRename, onRestart, onMove, returnFocus, ...actions }: SessionMenuItemsProps) {
  const items = [...(session.resumable && onResume ? [{ label: 'Resume', act: onResume }] : []), ...useSessionItems(session, { ...actions, onRename: () => onRename(returnFocus), onRestart: () => onRestart(returnFocus), onMove: () => onMove(returnFocus) })]
  const windows = useNewWindows()
  return (
    <>
      <OpenInItems href={href} />
      {windows && <DropdownMenuSeparator />}
      {items.map(({ label, act }) => (
        <DropdownMenuItem key={label} className={label === 'Delete' ? 'min-tap-44 text-destructive-text' : 'min-tap-44'} onSelect={() => act()}>
          {label}
        </DropdownMenuItem>
      ))}
    </>
  )
}

/** SessionMenu is the same on a pane of a list. What an ended session is there for stays in view, and
 *  the rest is in a menu. It lies above the link that covers the pane. */
export function SessionMenu({ session, name, onResume, ...actions }: SessionActionHandlers & { session: Session; name: string }) {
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
          <SessionMenuItems session={session} {...actions} />
        </DropdownMenuContent>
      </DropdownMenu>
    </span>
  )
}
