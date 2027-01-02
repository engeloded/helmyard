import { Link } from '@tanstack/react-router'
import { PanelLeftOpen, Play, Search, ServerOff, SquareTerminal } from 'lucide-react'
import { useRef, useState, type ReactNode } from 'react'
import { awayServers } from '@/components/ServersAway'
import { StateDot } from '@/components/StateDot'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { useListKeys } from '@/hooks/useListKeys'
import { useOpens } from '@/hooks/useOpens'
import { useOpenInView } from '@/hooks/useOpenInView'
import { useOpenSession } from '@/hooks/useOpenSession'
import { useSessionSource, type ListedSession, type OutsideWait } from '@/hooks/useSessionSource'
import { useSteadyOrder } from '@/hooks/useSteadyOrder'
import { useStill } from '@/hooks/useStill'
import { answerView } from '@/lib/answerView'
import { initials } from '@/lib/initials'
import { formatElapsed } from '@/lib/relativeTime'
import { sessionLine } from '@/lib/sessionLine'
import { sessionLabel } from '@/lib/sessionName'
import { isShell } from '@/lib/sessionKind'
import { inOrder, isBlocked, isWaiting } from '@/lib/sessionOrder'
import { isQuestion, LOOKS } from '@/lib/sessionState'
import { useLabel } from '@/lib/keys/store'
import type { InstallPromptState } from '@/lib/useInstallPrompt'
import { cn } from '@/lib/utils'
import { sessionHref } from '@/lib/workspace/address'
import { navItems } from '@/routes/Nav'
import { useShell } from '@/routes/shellContext'
import { OpenInItems, usePointMenu } from '@/components/workspace/OpenIn'
import { SidebarSplitMenu } from '@/components/workspace/TabButtons'
import { MoreMenu } from './MoreMenu'

interface RailProps {
  bell: ReactNode
  install: InstallPromptState
  phone?: boolean
  onNew: () => void
  onExpand: () => void
}

const TILE = 'relative grid h-[2.625rem] w-[2.625rem] shrink-0 place-items-center rounded-[0.8125rem] bg-secondary text-[13px] font-semibold text-secondary-foreground outline-none hover:brightness-110 focus-visible:ring-2 focus-visible:ring-ring'
const AMBER_TILE = 'bg-warning-soft text-warning-foreground shadow-[inset_0_0_0_1px_hsl(var(--warning-border))]'
const keyOf = ({ server, wait }: OutsideWait) => `outside ${server} ${wait.key}`

function TileTip({ name, told, blocked }: { name: string; told: string; blocked: boolean }) {
  return (
    <>
      <span className="block font-medium">{name}</span>
      <span className={cn('block text-[13px] first-letter:uppercase', blocked ? 'text-warning-foreground' : 'text-muted-foreground')}>{told}</span>
    </>
  )
}

/** Rail is the sidebar collapsed to a column of tiles, one for each session. */
export function Rail({ bell, install, onNew, onExpand, phone }: RailProps) {
  const label = useLabel()
  const { browser, healthz, openPalette, daemonStatus, hasTabs, servers } = useShell()
  const away = awayServers(servers).map(({ name }) => name).join(', ')
  const source = useSessionSource()
  const list = useRef<HTMLDivElement>(null)
  const { isStill, holds } = useStill()
  const open = useOpenSession()
  // A tile says nothing of the session that another one helps, so helpers show only when they wait.
  // The server filter has no room here, and hides nothing.
  const sections = useSteadyOrder(source, isStill, null)
  // While the list is held, a tile that showed stays.
  const showed = useRef<ReadonlySet<string>>(new Set())
  const isShown = (item: ListedSession) => !item.helperOf || isWaiting(item) || item.ref === open || (isStill && showed.current.has(item.ref))
  const shownIn = (some: typeof sections) => inOrder(some).filter(isShown)
  const waiting = sections.filter((section) => section.waits)
  const quiet = shownIn(sections.filter((section) => !section.waits))
  const items = [...waiting.flatMap((section) => [...shownIn([section]).map((item) => item.ref), ...section.outside.map(keyOf)]), ...quiet.map((item) => item.ref)]
  showed.current = new Set(items)
  const { keys, tabIndexOf } = useListKeys(list, items, open)
  useOpenInView(list, items, open, source.isWhole)
  const opens = useOpens(true)
  const [pointed, setPointed] = useState('')
  const point = usePointMenu(<OpenInItems href={pointed} />)
  const button = 'min-tap-44 shrink-0 text-muted-foreground'

  const tile = (item: ListedSession) => {
    const { session, ref, wait } = item
    const server = source.servers.length > 1 ? source.servers.find(({ key }) => key === item.server) : undefined
    const { tone, state, when } = sessionLine(item, server)
    const name = sessionLabel(session)
    const blocked = isBlocked(item)
    const told = [when && when !== state ? `${state}, ${when}` : state, server?.name].filter(Boolean).join(' · ')
    return (
      <Tip
        key={ref}
        side="right"
        label={<TileTip name={name} told={told} blocked={blocked} />}
      >
        <Link
          to="/sessions/$sessionId"
          params={{ sessionId: ref }}
          search={wait ? answerView(wait) : {}}
          {...opens(ref === open)}
          onContextMenu={(event) => {
            if (item.stale) return
            setPointed(sessionHref(ref, wait && answerView(wait).view))
            point.onContextMenu(event)
          }}
          data-item={ref}
          data-name={name}
          data-session={ref}
          tabIndex={tabIndexOf(ref)}
          aria-label={`${name}, ${told}`}
          aria-current={ref === open ? 'page' : undefined}
          className={cn(
            TILE,
            blocked && AMBER_TILE,
            item.stale && 'opacity-75',
            ref === open && 'outline-2 outline-offset-2 outline-ring',
          )}
        >
          {isShell(session) ? <SquareTerminal aria-hidden="true" className="h-4 w-4" /> : <span aria-hidden="true">{initials(name)}</span>}
          <StateDot tone={tone} label={state} className="absolute -right-0.5 -top-0.5 rounded-full bg-card p-0.5" />
        </Link>
      </Tip>
    )
  }

  // It has no page. The open sidebar says where it is.
  const outsideTile = (waits: OutsideWait) => {
    const { wait } = waits
    const blocked = isQuestion(wait)
    const server = source.servers.length > 1 ? source.servers.find(({ key }) => key === waits.server) : undefined
    const { tone, label: state } = LOOKS[blocked ? 'needs_you' : 'finished']
    const told = [`${state}, ${formatElapsed(wait.since)}`, server?.name].filter(Boolean).join(' · ')
    return (
      <Tip key={keyOf(waits)} side="right" label={<TileTip name={wait.name} told={told} blocked={blocked} />}>
        <button type="button" data-item={keyOf(waits)} data-name={wait.name} tabIndex={tabIndexOf(keyOf(waits))} aria-label={`${wait.name}, ${told}`} onClick={onExpand} className={cn(TILE, blocked && AMBER_TILE)}>
          <span aria-hidden="true">{initials(wait.name)}</span>
          <StateDot tone={tone} label={state} className="absolute -right-0.5 -top-0.5 rounded-full bg-card p-0.5" />
        </button>
      </Tip>
    )
  }

  return (
    <>
      <div className="flex shrink-0 flex-col items-center gap-1 pb-1.5">
        <Tip label={phone ? undefined : 'Open the sidebar'} side="right">
          <Button variant="ghost" size="icon" className={cn(button, phone && 'h-12 w-auto flex-col gap-0.5 px-1 text-[10px]')} aria-label={phone ? 'Sessions' : 'Open the sidebar'} data-sidebar-toggle onClick={onExpand}>
            <PanelLeftOpen aria-hidden="true" className="h-5 w-5" />
            {phone && 'Sessions'}
          </Button>
        </Tip>
        <Tip label="New session" side="right">
          <Button size="icon" className="min-tap-44 shrink-0" aria-label="New session" onClick={onNew}>
            <Play aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
        <Tip label={label('Search or start anything', 'palette')} side="right">
          <Button variant="ghost" size="icon" className={button} aria-label="Search or start anything" onClick={openPalette}>
            <Search aria-hidden="true" className="h-5 w-5" />
          </Button>
        </Tip>
        {bell}
        {/* Why, and a way to try again, are in the open sidebar. */}
        {away && (
          <Tip label={`Cannot be reached: ${away}`} side="right">
            <Button variant="ghost" size="icon" className={button} aria-label={`Cannot be reached: ${away}`} onClick={onExpand}>
              <ServerOff aria-hidden="true" className="h-5 w-5" />
            </Button>
          </Tip>
        )}
      </div>
      <div
        ref={list}
        role="navigation"
        aria-label="Sessions"
        data-session-list
        className={cn(
          'no-scrollbar flex w-full flex-1 flex-col items-center gap-1.5 overflow-y-auto overscroll-contain border-t border-border py-2.5',
          // Keep room for one whole tile and its padding when the footer has to scroll.
          items.length > 0 ? 'min-h-16' : 'min-h-0',
          daemonStatus === 'down' && 'opacity-60',
        )}
        {...keys}
        {...holds}
      >
        {waiting.flatMap((section) => [...shownIn([section]).map(tile), ...section.outside.map(outsideTile)])}
        {waiting.length > 0 && quiet.length > 0 && <hr className="my-1 w-7 shrink-0 border-border" />}
        {quiet.map(tile)}
      </div>
      {point.menu}
      <div className="no-scrollbar grid min-h-14 auto-rows-max justify-items-center gap-1 overflow-y-auto border-t border-border pt-1.5">
        {!hasTabs && <SidebarSplitMenu side="right" />}
        <MoreMenu install={install} side="right" pages={navItems(healthz, browser?.canBrowse)} />
      </div>
    </>
  )
}
