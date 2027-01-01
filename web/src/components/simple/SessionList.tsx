import { ChevronDown, ChevronRight, Play } from 'lucide-react'
import { Fragment, useRef, useState, type ReactNode } from 'react'
import { useSessionDialogs, type ActionsOf } from '@/components/SessionDialogs'
import { StateDot } from '@/components/StateDot'
import { Button } from '@/components/ui/button'
import { useListKeys } from '@/hooks/useListKeys'
import { useOpenInView } from '@/hooks/useOpenInView'
import { useOpenSession } from '@/hooks/useOpenSession'
import { useServerFilter } from '@/hooks/useServerFilter'
import { useSessionSource, type ListServer, type OutsideWait } from '@/hooks/useSessionSource'
import { useStill } from '@/hooks/useStill'
import { useSteadyOrder } from '@/hooks/useSteadyOrder'
import { plural } from '@/lib/plural'
import { formatElapsed } from '@/lib/relativeTime'
import { ARRIVALS, inOrder, onServer, type Block, type ListGroup } from '@/lib/sessionOrder'
import { LOOKS } from '@/lib/sessionState'
import { cn } from '@/lib/utils'
import { useShell } from '@/routes/shellContext'
import { AMBER, ListRow, rowLook } from './ListRow'
import { ServerFilter, ServerNotes } from './ServerFilter'
import { ServerName } from './ServerName'
import { useRowMenu } from './useRowMenu'

/** How many helpers hang under a session before the others are folded, as on the home page. */
const HELPERS_SHOWN = 3
const foldOf = ({ item }: Block) => `helpers of ${item.ref}`

interface SessionListProps {
  /** The rows of a phone are made for a thumb, and the page scrolls and not the list. */
  isPhone?: boolean
  /** A phone sheet has touch-sized rows and its own scrolling list. */
  inDrawer?: boolean
  pageFilter?: { only: string | null; explicit: boolean; onOnly: (server: string | null) => void }
  heading?: ReactNode
  /** Starts a session, on that server when one is named. */
  onNew: (server?: string) => void
}

/** The sidebar list owns its action dialogs. */
export function SessionList(props: SessionListProps) {
  const { toast, servers } = useShell()
  const { actionsOf, dialog } = useSessionDialogs(toast, () => {}, servers)
  return <><SessionListContent {...props} actionsOf={actionsOf} />{dialog}</>
}

/** The rows take their actions from the shell or page that owns the dialogs. */
export function SessionListContent({ isPhone = false, inDrawer = false, pageFilter, heading, onNew, actionsOf }: SessionListProps & { actionsOf: ActionsOf }) {
  const { snapshot, daemonStatus } = useShell()
  const source = useSessionSource()
  const { servers } = source
  const saved = useServerFilter(servers)
  const filter = pageFilter?.explicit ? pageFilter.only : saved.filter
  const setFilter = (server: string | null) => {
    saved.setFilter(server)
    if (pageFilter?.explicit) pageFilter.onOnly(server)
  }
  const listed = onServer(source, filter)
  const list = useRef<HTMLDivElement>(null)
  const { isStill, holds } = useStill()
  const groups = useSteadyOrder(listed, isStill, filter)
  const [unfolded, setUnfolded] = useState<ReadonlySet<string>>(new Set())
  const open = useOpenSession()

  const shownIn = (block: Block) => (unfolded.has(foldOf(block)) ? block.helpers : block.helpers.slice(0, HELPERS_SHOWN))
  const keysOf = (block: Block) => [block.item.ref, ...shownIn(block).map((helper) => helper.ref), ...(block.helpers.length > HELPERS_SHOWN ? [foldOf(block)] : [])]
  const items = groups.flatMap((group) => group.blocks.flatMap(keysOf))
  const { keys, tabIndexOf } = useListKeys(list, items, open)
  useOpenInView(list, items, open, source.isWhole)
  const rowMenu = useRowMenu(list, inOrder(groups), actionsOf)

  const serverOf = (key: string) => (servers.length > 1 ? servers.find((server) => server.key === key) : undefined)
  const toggle = (fold: string) => setUnfolded((was) => new Set(was.has(fold) ? [...was].filter((one) => one !== fold) : [...was, fold]))
  const rowOf = (item: Block['item'], isHelper = false) => (
    <ListRow key={item.ref} item={item} server={serverOf(item.server)} isOpen={item.ref === open} isHelper={isHelper} isPhone={isPhone} tabIndex={tabIndexOf(item.ref)} menuFrom={rowMenu.openedBy(item.ref)} onMenu={(from, anchor) => rowMenu.show(item.ref, from, anchor)} onMenuClose={rowMenu.close} />
  )
  const foldRow = (block: Block) => {
    const fold = foldOf(block)
    const isOpen = unfolded.has(fold)
    const Chevron = isOpen ? ChevronDown : ChevronRight
    const label = isOpen ? 'Show fewer helpers' : plural(block.helpers.length - HELPERS_SHOWN, 'more helper')
    return (
      <button key={fold} type="button" data-item={fold} data-name={label} tabIndex={tabIndexOf(fold)} aria-expanded={isOpen} onClick={() => toggle(fold)} className="min-tap-44 ml-5 flex h-8 items-center gap-2 rounded-xl px-2.5 text-[13px] text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring">
        <Chevron aria-hidden="true" className="h-3.5 w-3.5" />
        {label}
      </button>
    )
  }
  const rowsOf = (block: Block) => [rowOf(block.item), ...shownIn(block).map((helper) => rowOf(helper, true)), ...(block.helpers.length > HELPERS_SHOWN ? [foldRow(block)] : [])]
  const projectRows = (blocks: Block[]) => {
    const projects = new Map<string, { title?: string; rows: ReactNode[] }>()
    for (const block of blocks) {
      const key = block.project ? `project ${block.project.key}` : 'ungrouped'
      const project = projects.get(key) ?? { title: block.project?.title, rows: [] }
      projects.set(key, {
        ...project,
        rows: [...project.rows, ...rowsOf(block)],
      })
    }
    return [...projects].map(([key, { title, rows }]) => title ? (
      <section key={key} aria-label={title}>
        <h3 className="truncate px-2.5 pb-0.5 pt-1 text-xs text-muted-foreground" title={title}>{title}</h3>
        {rows}
      </section>
    ) : <Fragment key={key}>{rows}</Fragment>)
  }
  const groupOf = (group: ListGroup) => (
    <section key={group.key} aria-label={group.title}>
      <h2 className={cn('flex items-center gap-2 px-2.5 pb-1 pt-3 font-medium', isPhone ? 'text-[13px]' : 'text-xs', group.key === 'needs you' ? 'text-warning-foreground' : group.key === 'finished' ? 'text-news-text' : 'text-muted-foreground')}>
        <span className="min-w-0 truncate" title={group.title}>
          {group.title}
        </span>
        <span className="ml-auto tabular-nums">{group.outside.length + group.blocks.reduce((sum, { helpers }) => sum + 1 + helpers.length, 0)}</span>
      </h2>
      {group.key === ARRIVALS ? group.blocks.flatMap(rowsOf) : projectRows(group.blocks)}
      {group.outside.map((wait) => (
        <OutsideRow key={wait.wait.key} {...wait} from={serverOf(wait.server)} isPhone={isPhone} isAmber={group.key === 'needs you'} />
      ))}
    </section>
  )

  const chosen = servers.find((server) => server.key === filter)
  // The page of a phone has its own words for that, with a way to start.
  const isEmpty = snapshot !== null && groups.length === 0 && (chosen !== undefined || !isPhone || inDrawer)
  const scrolls = !isPhone || inDrawer
  return (
    <div className={cn('flex min-h-0 flex-col', scrolls && 'flex-1')}>
      <div className={cn('shrink-0', scrolls && 'px-3 py-2')}>
        {heading ?? <p className="text-xs font-medium text-muted-foreground">Active sessions</p>}
      </div>
      {servers.length > 1 && (
        <div className={cn('shrink-0 space-y-1.5 pb-1', scrolls && 'px-3')}>
          <ServerFilter source={source} filter={filter} onFilter={setFilter} />
          <ServerNotes source={source} filter={filter} onFilter={setFilter} />
        </div>
      )}
      <div
        ref={list}
        data-session-list
        role="navigation"
        aria-label="Sessions"
        // While SessionBay is away this is the last that is known.
        className={cn(scrolls ? 'min-h-0 flex-1 overflow-y-auto overscroll-contain px-2 pb-2' : '-mx-1', daemonStatus === 'down' && 'opacity-60')}
        {...keys}
        {...holds}
      >
        {groups.map(groupOf)}
        {isEmpty && (
          <div className="flex flex-col items-center gap-3 px-4 py-7 text-center text-sm text-muted-foreground">
            <p>{chosen ? `Nothing runs on ${chosen.name}.` : 'Nothing is running.'}</p>
            {chosen && (
              <>
                <Button variant="outline" size="sm" className="gap-2 text-foreground" disabled={!chosen.online} onClick={() => onNew(chosen.key)}>
                  <Play aria-hidden="true" className="h-4 w-4" />
                  Start one there
                </Button>
                <Button variant="ghost" size="sm" onClick={() => setFilter(null)}>
                  Show all servers
                </Button>
              </>
            )}
          </div>
        )}
        {!snapshot && <p className="animate-pulse px-2.5 py-4 text-sm text-muted-foreground">Loading…</p>}
        {rowMenu.menu}
      </div>
    </div>
  )
}

/** A wait of an agent that the app did not start. There is no page to open, so it says where it is. */
function OutsideRow({ wait, from, isPhone, isAmber }: OutsideWait & { from?: ListServer; isPhone: boolean; isAmber: boolean }) {
  return (
    <div className={cn(rowLook(isPhone), 'mb-px', isAmber && AMBER)} title={`${wait.message}\n${wait.cwd}`}>
      <StateDot {...LOOKS[isAmber ? 'needs_you' : 'finished']} className="h-5" />
      <div className="min-w-0 flex-1">
        <p className="flex items-center gap-2">
          <span className="min-w-0 flex-1 truncate text-sm font-medium leading-5">{wait.name}</span>
          <span className="shrink-0 text-xs tabular-nums text-muted-foreground">{formatElapsed(wait.since)}</span>
        </p>
        <p className="truncate text-[13px] leading-5">{wait.message}</p>
        <p className="flex min-w-0 items-center gap-2">
          <span className="min-w-0 flex-1 truncate font-mono text-xs text-muted-foreground">{wait.cwd}</span>
          {from && <ServerName server={from} className="max-w-[5.25rem] shrink-0" />}
        </p>
      </div>
    </div>
  )
}
