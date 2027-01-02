import { Play, Search } from 'lucide-react'
import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { StateDot } from '@/components/StateDot'
import { useSessionSource, type ListedSession } from '@/hooks/useSessionSource'
import type { WorkspaceDesk } from '@/lib/workspace/desk'
import { answerView } from '@/lib/answerView'
import { editorPagePath } from '@/lib/editor'
import { folderName } from '@/lib/folderName'
import { navItems } from '@/lib/navigation'
import { sessionLabel } from '@/lib/sessionName'
import { arrange, inOrder, isBlocked } from '@/lib/sessionOrder'
import { sessionLine } from '@/lib/sessionLine'
import { sessionHref } from '@/lib/workspace/address'
import { takeFrame } from '@/lib/workspace/frames'
import { paneShowing } from '@/lib/workspace/open'
import type { Workspace } from '@/lib/workspace/state'
import { cn } from '@/lib/utils'
import { useShell } from '@/routes/shellContext'

interface Offer {
  key: string
  name: string
  hint?: string
  isAmber?: boolean
  mark: ReactNode
  choose: () => void
}

interface PickerProps {
  id: number
  ws: Workspace
  desk: WorkspaceDesk
  onNew: () => void
  /** Shows for a moment which pane this is. */
  onFlash: () => void
}

const ICON = 'h-4 w-4 shrink-0 text-muted-foreground'

/** Picker asks what goes into a new pane: the sessions, those that wait first, and available pages. */
export function Picker({ id, ws, desk, onNew, onFlash }: PickerProps) {
  const { browser, healthz } = useShell()
  const source = useSessionSource()
  const [query, setQuery] = useState('')
  const [at, setAt] = useState(0)
  const input = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLUListElement>(null)
  const listId = useId()
  const flash = useRef(onFlash)
  flash.current = onFlash
  useEffect(() => takeFrame(id, { send: () => {}, focus: () => input.current?.focus(), flash: () => flash.current() }), [id])

  const open = (href: string) => desk.hear(id, { kind: 'open', href, place: 'here' })
  const ofSession = (item: ListedSession): Offer => {
    const { ref, session, wait } = item
    const href = sessionHref(ref, wait && answerView(wait).view)
    const { tone, state } = sessionLine(item)
    const isAmber = isBlocked(item)
    const isOpen = paneShowing(ws, href) !== undefined
    return {
      key: ref,
      name: sessionLabel(session),
      hint: isOpen ? 'Open, moves here' : isAmber ? 'Needs you' : folderName(session.cwd),
      isAmber: isAmber && !isOpen,
      mark: <StateDot tone={tone} label={state} />,
      choose: () => open(href),
    }
  }
  const pages: Offer[] = [
    ...navItems(healthz, browser?.canBrowse).map(({ to, label, icon: Icon }): Offer => ({
      key: `page-${to}`,
      name: label,
      hint: to === '/editor' ? 'VS Code' : to === '/' ? 'What needs your attention' : undefined,
      mark: <Icon aria-hidden="true" className={ICON} />,
      choose: () => open(to === '/editor' ? editorPagePath(healthz?.default_cwd) : to),
    })),
    { key: 'new', name: 'New session', mark: <Play aria-hidden="true" className={ICON} />, choose: onNew },
  ]
  const words = query.trim().toLowerCase()
  const offers = [...inOrder(arrange(source)).map(ofSession), ...pages].filter(({ name, hint }) => `${name} ${hint ?? ''}`.toLowerCase().includes(words))
  const chosen = Math.min(at, offers.length - 1)

  useEffect(() => {
    list.current?.children[chosen]?.scrollIntoView?.({ block: 'nearest' })
  }, [chosen])

  const onKeyDown = (event: KeyboardEvent) => {
    if (event.nativeEvent.isComposing) return
    const step = event.key === 'ArrowDown' ? 1 : event.key === 'ArrowUp' ? -1 : 0
    if (step && offers.length > 0) setAt((chosen + step + offers.length) % offers.length)
    else if (event.key === 'Enter') offers[chosen]?.choose()
    else if (event.key === 'Escape') desk.command('close', id)
    else return
    event.preventDefault()
  }

  return (
    <div data-picker className="flex h-full flex-col overflow-y-auto p-4">
      <div className="m-auto flex max-h-full min-h-0 w-full max-w-lg flex-col">
        <h2 className="px-1 pb-2.5 text-xl font-semibold tracking-tight">What goes here?</h2>
        <div className="relative shrink-0">
          <Search aria-hidden="true" className="absolute left-3.5 top-3.5 h-4 w-4 text-muted-foreground" />
          <input
            ref={input}
            role="combobox"
            aria-expanded="true"
            aria-controls={listId}
            aria-activedescendant={offers[chosen] && `${listId}-${offers[chosen].key}`}
            aria-label="Search sessions and pages"
            placeholder="Search sessions and pages"
            autoComplete="off"
            value={query}
            onChange={(event) => {
              setQuery(event.target.value)
              setAt(0)
            }}
            onKeyDown={onKeyDown}
            className="h-11 w-full rounded-xl border border-input bg-background pl-10 pr-3 text-base outline-none focus-visible:ring-2 focus-visible:ring-ring md:text-sm"
          />
        </div>
        <ul ref={list} id={listId} role="listbox" aria-label="Sessions and pages" className="mt-2 min-h-0 overflow-y-auto">
          {offers.map((offer, i) => (
            <li
              key={offer.key}
              id={`${listId}-${offer.key}`}
              role="option"
              aria-selected={i === chosen}
              onPointerMove={() => i !== chosen && setAt(i)}
              onClick={offer.choose}
              className={cn('min-tap-44 flex min-h-10 cursor-default items-center gap-3 rounded-xl px-3 text-sm', i === chosen && 'bg-accent text-accent-foreground')}
            >
              <span className="flex w-4 shrink-0 justify-center">{offer.mark}</span>
              <span className="min-w-0 truncate font-medium">{offer.name}</span>
              {offer.hint && <span className={cn('ml-auto max-w-[45%] shrink-0 truncate pl-2 text-xs', offer.isAmber ? 'text-warning-foreground' : 'text-muted-foreground')}>{offer.hint}</span>}
            </li>
          ))}
        </ul>
        {offers.length === 0 && <p className="px-3 py-4 text-sm text-muted-foreground">Nothing has that name.</p>}
      </div>
    </div>
  )
}
