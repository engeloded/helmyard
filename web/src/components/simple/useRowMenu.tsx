import { useRef, useState, type ReactNode, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { SessionMenuItems } from '@/components/SessionActions'
import type { ActionsOf } from '@/components/SessionDialogs'
import { DropdownMenu, DropdownMenuContent, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import type { ListedSession } from '@/hooks/useSessionSource'
import { itemsOf } from '@/hooks/useStill'
import { answerView } from '@/lib/answerView'
import { sessionLabel } from '@/lib/sessionName'
import { sessionHref } from '@/lib/workspace/address'
import { GroupMenuItems, type GroupActions } from './GroupMenu'

/** What opened it: the button of the row (also by a hold or the keys), or a right-click. */
export type MenuFrom = 'button' | 'point'
export interface MenuAnchor { x: number; y: number; width: number; height: number }

/** A session that is stopping has only what can be done with the group that it leads. */
export const hasRowMenu = ({ session, stale }: ListedSession, group?: GroupActions) => !stale && (session.state !== 'stopping' || group !== undefined)

/** useRowMenu is the one menu of the rows of a list. It stands apart from them, so that it stays while
 *  its row moves to another group. It closes when its session leaves the list. */
export function useRowMenu(list: RefObject<HTMLElement | null>, shown: ListedSession[], actionsOf: ActionsOf, groupOf: (lead: string) => GroupActions | undefined): {
  openedBy: (ref: string) => MenuFrom | undefined
  show: (ref: string, from: MenuFrom, anchor: MenuAnchor) => void
  close: () => void
  menu: ReactNode
} {
  const [at, setAt] = useState<{ ref: string; from: MenuFrom; anchor: MenuAnchor }>()
  const [isOpen, setOpen] = useState(false)
  // Read when the menu has gone, to give the focus back.
  const last = useRef(at)
  const item = at && shown.find((one) => one.ref === at.ref && hasRowMenu(one, groupOf(one.ref)))
  if (isOpen && !item) setOpen(false)

  const linkOf = (ref: string) => itemsOf(list.current).find((one) => one.dataset.item === ref)
  /** The row as it is now, which may be another element than the one the menu came from. */
  const giveFocusBack = (event: Event) => {
    event.preventDefault()
    if (!last.current) return
    const link = linkOf(last.current.ref)
    const button = link?.closest('[data-row]')?.querySelector<HTMLElement>('[data-row-menu]')
    const target = (last.current.from === 'button' ? button : link) ?? itemsOf(list.current).find((one) => one.tabIndex === 0)
    target?.focus()
  }

  const items = () => {
    if (!at || !item) return null
    const { session, ref, wait } = item
    const actions = actionsOf(session)
    // A dialog that was reached by a right-click returns to the row.
    const back = () => (at.from === 'point' ? linkOf(ref) : undefined)
    const group = groupOf(ref)
    const isStopping = session.state === 'stopping'
    return (
      <>
        {!isStopping && (
          <SessionMenuItems
            {...actions}
            session={session}
            href={sessionHref(ref, wait && answerView(wait).view)}
            onRename={() => actions.onRename(back())}
            onRestart={() => actions.onRestart(back())}
            onMove={() => actions.onMove(back())}
          />
        )}
        {group && (
          <>
            {!isStopping && <DropdownMenuSeparator />}
            <p className="max-w-64 truncate px-2.5 py-1 text-xs text-muted-foreground">{group.title}</p>
            <GroupMenuItems {...group} />
          </>
        )}
      </>
    )
  }

  const isPoint = at?.from === 'point'
  return {
    openedBy: (ref) => (isOpen && at?.ref === ref ? at.from : undefined),
    show: (ref, from, anchor) => {
      last.current = { ref, from, anchor }
      setAt(last.current)
      setOpen(true)
    },
    close: () => setOpen(false),
    // The root is always there: it has to see the key that opens it, to start at the first item.
    menu: (
      <DropdownMenu open={isOpen} onOpenChange={setOpen}>
        {at && createPortal(
          <DropdownMenuTrigger asChild>
            <span aria-hidden="true" tabIndex={-1} className="pointer-events-none fixed" style={{ left: at.anchor.x, top: at.anchor.y, width: at.anchor.width, height: at.anchor.height }} />
          </DropdownMenuTrigger>,
          document.body,
        )}
        <DropdownMenuContent
          align={isPoint ? 'start' : 'end'}
          sideOffset={isPoint ? 2 : 4}
          className={isPoint ? 'min-w-52' : undefined}
          aria-labelledby={undefined}
          aria-label={item && `Actions for ${sessionLabel(item.session)}`}
          onCloseAutoFocus={giveFocusBack}
        >
          {items()}
        </DropdownMenuContent>
      </DropdownMenu>
    ),
  }
}
