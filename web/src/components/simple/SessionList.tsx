import { Play } from 'lucide-react'
import { useLayoutEffect, useRef, useState, type ComponentProps, type ReactNode } from 'react'
import { EndSessionsDialog, type EndAsk } from '@/components/EndSessionsDialog'
import { useSessionDialogs, type ActionsOf } from '@/components/SessionDialogs'
import { Button } from '@/components/ui/button'
import { useFolds } from '@/hooks/useFolds'
import { useListKeys } from '@/hooks/useListKeys'
import { useOpenInView } from '@/hooks/useOpenInView'
import { useOpenSession } from '@/hooks/useOpenSession'
import { projectNames, useProjectFilter, useServerFilter } from '@/hooks/useServerFilter'
import { useSessionSource, type ListedSession } from '@/hooks/useSessionSource'
import { useStill } from '@/hooks/useStill'
import { useSteadyOrder } from '@/hooks/useSteadyOrder'
import { splitRef } from '@/lib/serverRef'
import { sessionLabel } from '@/lib/sessionName'
import { inOrder, isDimmed, NO_PROJECT, onProject, onServer, sectionOf as stateOf, type Block, type ListSection } from '@/lib/sessionOrder'
import { cn } from '@/lib/utils'
import { useShell } from '@/routes/shellContext'
import { FoldedLead, GroupHeading, LeadChevron, SectionHeading } from './GroupLines'
import type { GroupActions } from './GroupMenu'
import { ListRow } from './ListRow'
import { OutsideRow } from './OutsideRow'
import { PinnedTitle, pinData, sectionPin, usePinnedTitle } from './PinnedTitle'
import { FilterNotes, ListFilter, projectPart, serverPart } from './ListFilter'
import { useRowMenu } from './useRowMenu'

interface SessionListProps {
  /** The rows of a phone are made for a thumb, and the page scrolls and not the list. */
  isPhone?: boolean
  /** A phone sheet has touch-sized rows and its own scrolling list. */
  inDrawer?: boolean
  pageFilter?: { only: string | null; explicit: boolean; onOnly: (server: string | null) => void }
  heading?: ReactNode
  /** Starts a session, on that server when one is named, in that group of it. */
  onNew: (server?: string, group?: string) => void
}

/** The sidebar list owns its action dialogs. */
export function SessionList(props: SessionListProps) {
  const { toast, servers } = useShell()
  const { actionsOf, dialog } = useSessionDialogs(toast, () => {}, servers)
  return <><SessionListContent {...props} actionsOf={actionsOf} />{dialog}</>
}

/** The rows take their actions from the shell or page that owns the dialogs. */
export function SessionListContent({ isPhone = false, inDrawer = false, pageFilter, heading, onNew, actionsOf }: SessionListProps & { actionsOf: ActionsOf }) {
  const { snapshot, daemonStatus, toast } = useShell()
  const [ending, setEnding] = useState<EndAsk | null>(null)
  const source = useSessionSource()
  const { servers } = source
  const saved = useServerFilter(servers)
  const filter = pageFilter?.explicit ? pageFilter.only : saved.filter
  const setFilter = (server: string | null) => {
    saved.setFilter(server)
    if (pageFilter?.explicit) pageFilter.onOnly(server)
  }
  const names = projectNames(snapshot?.projects)
  const { filter: project, setFilter: setProject } = useProjectFilter(names)
  const listed = onProject(onServer(source, filter), project)
  const list = useRef<HTMLDivElement>(null)
  const { isStill, holds } = useStill()
  const sections = useSteadyOrder(listed, isStill, `${filter} ${project}`)
  const { folded, toggle } = useFolds()
  const open = useOpenSession()

  const isFolded = (key: string) => folded.has(key)
  const keysOf = ({ id, group, lead, items }: Block) => {
    const isShut = group !== undefined && isFolded(`group ${group.key}`)
    if (lead) return isShut ? [lead] : items.map(({ ref }) => ref)
    const rows = isShut ? [] : items.map(({ ref }) => ref)
    return group ? [`group ${id}`, ...rows] : rows
  }
  const items = sections.flatMap((section) => [`section ${section.key}`, ...(isFolded(`section ${section.key}`) ? [] : section.blocks.flatMap(keysOf))])
  // Tab comes in at the open session, else at the first row, and not at a title.
  const { keys, tabIndexOf } = useListKeys(list, items, open && items.includes(open) ? open : items.find((key) => !key.includes(' ')))
  useOpenInView(list, items, open, source.isWhole)

  const titleOf = ({ group, lead, items: members }: Block) => {
    const head = members.find(({ ref }) => ref === lead)
    return head ? sessionLabel(head.session) : group!.title
  }
  // Nothing starts or ends on a server that does not answer.
  const actionsOfGroup = (block: Block): GroupActions | undefined => {
    const { group, items: members } = block
    if (!group || members.every(({ stale }) => stale)) return undefined
    const title = titleOf(block)
    return {
      title,
      onNew: () => onNew(members[0].server, splitRef(group.key).id),
      onEnd: () => setEnding({ from: 'group', title, refs: members.map(({ ref }) => ref) }),
    }
  }
  // The menu of a lead has what can be done with its group.
  const groupLedBy = (ref: string) => {
    const block = sections.flatMap(({ blocks }) => blocks).find(({ lead }) => lead === ref)
    return block && actionsOfGroup(block)
  }
  const rowMenu = useRowMenu(list, inOrder(sections), actionsOf, groupLedBy)

  // Folding puts another line in the place of the chevron's, which then takes the focus.
  const refocus = useRef<string>(undefined)
  useLayoutEffect(() => {
    if (refocus.current === undefined) return
    const chevrons = [...(list.current?.querySelectorAll<HTMLElement>('[data-row-fold]') ?? [])]
    chevrons.find((chevron) => chevron.dataset.rowFold === refocus.current)?.focus()
    refocus.current = undefined
  })
  const toggleLead = (name: string, key: string) => {
    if (document.activeElement instanceof HTMLElement && document.activeElement.dataset.rowFold === name) refocus.current = name
    toggle(key)
  }

  const serverOf = (key: string) => (servers.length > 1 ? servers.find((server) => server.key === key) : undefined)
  const rowOf = (item: ListedSession, more?: { place?: ComponentProps<typeof ListRow>['place']; isDimmed?: boolean; chevron?: ReactNode; group?: GroupActions }) => (
    <ListRow key={item.ref} item={item} server={serverOf(item.server)} isOpen={item.ref === open} isPhone={isPhone} tabIndex={tabIndexOf(item.ref)} menuFrom={rowMenu.openedBy(item.ref)} onMenu={(from, anchor) => rowMenu.show(item.ref, from, anchor)} onMenuClose={rowMenu.close} {...more} />
  )
  const blockOf = (block: Block, section: ListSection) => {
    const { id, group, lead, items: members } = block
    if (!group) return members.map((item) => rowOf(item))
    const fold = `group ${group.key}`
    const isShut = isFolded(fold)
    const head = members.find(({ ref }) => ref === lead)
    const member = (item: ListedSession) => rowOf(item, { place: { ...block.places!.get(item.ref)!, underLead: head !== undefined }, isDimmed: isDimmed(item, section.key) })
    const actions = actionsOfGroup(block)
    const line = { items: members, isFolded: isShut, open, isPhone, server: serverOf(members[0].server), actions }
    if (!head) {
      return (
        <section key={id} aria-label={group.title} {...pinData(fold, group.title, members.length, isShut, section.key, true)}>
          <GroupHeading id={id} title={group.title} tabIndex={tabIndexOf(`group ${id}`)} onToggle={() => toggle(fold)} {...line} />
          {!isShut && members.map(member)}
        </section>
      )
    }
    const name = sessionLabel(head.session)
    return (
      <section key={id} aria-label={name} {...pinData(fold, name, members.length, isShut, section.key, true)}>
        {isShut
          ? <FoldedLead lead={head} title={name} tabIndex={tabIndexOf(head.ref)} onToggle={() => toggleLead(name, fold)} {...line} />
          : <>
              {rowOf(head, { group: actions, isDimmed: isDimmed(head, section.key), chevron: <LeadChevron name={name} isFolded={false} isPhone={isPhone} onToggle={() => toggleLead(name, fold)} className={cn('absolute left-1.5', isPhone ? 'top-2' : 'top-1.5')} /> })}
              {members.filter((item) => item !== head).map(member)}
            </>}
      </section>
    )
  }
  const sectionOf = (section: ListSection) => {
    const fold = `section ${section.key}`
    const isShut = isFolded(fold)
    const idle = section.key === 'idle' ? section.blocks.flatMap((block) => block.items).filter((item) => stateOf(item) === 'idle') : []
    return (
      <section key={section.key} aria-label={section.title} {...sectionPin(section, fold, isShut, idle.length > 0)}>
        <SectionHeading section={section} isFolded={isShut} isPhone={isPhone} tabIndex={tabIndexOf(fold)} onToggle={() => toggle(fold)} onEnd={idle.length > 0 ? () => setEnding({ from: 'idle', refs: idle.map(({ ref }) => ref) }) : undefined} />
        {!isShut && section.blocks.map((block) => blockOf(block, section))}
        {!isShut && section.outside.map((wait) => (
          <OutsideRow key={wait.wait.key} {...wait} from={serverOf(wait.server)} isPhone={isPhone} isAmber={section.key === 'needs you'} />
        ))}
      </section>
    )
  }

  const { pinned, look, minimize, style } = usePinnedTitle(list, isPhone, toggle)
  const chosen = servers.find((server) => server.key === filter)
  const parts = [
    ...(names.length > 0 ? [projectPart(source, names, project, setProject)] : []),
    ...(servers.length > 1 ? [serverPart(source, filter, setFilter)] : []),
  ]
  const clear = () => {
    setProject(null)
    setFilter(null)
  }
  const where = [project !== null && (project === NO_PROJECT ? 'outside a project' : `in ${project}`), chosen && `on ${chosen.name}`].filter(Boolean).join(' ')
  // The page of a phone has its own words for that, with a way to start.
  const isEmpty = snapshot !== null && sections.length === 0 && (where !== '' || !isPhone || inDrawer)
  const scrolls = !isPhone || inDrawer
  return (
    <div className={cn('flex min-h-0 flex-col', scrolls && 'flex-1')}>
      {/* With something to choose, the filter is the title of the list. */}
      {(heading || parts.length === 0) && (
        <div className={cn('shrink-0', scrolls && 'px-3 py-2')}>
          {heading ?? <p className="text-xs font-medium text-muted-foreground">Active sessions</p>}
        </div>
      )}
      {parts.length > 0 && (
        <div className={cn('shrink-0 space-y-1.5 pb-1', scrolls && 'px-3', scrolls && !heading && 'pt-1')}>
          <ListFilter parts={parts} onClear={clear} />
          <FilterNotes source={source} shown={listed} server={filter} onClear={clear} />
        </div>
      )}
      <div
        ref={list}
        onScroll={look}
        style={scrolls ? style : undefined}
        data-session-list
        role="navigation"
        aria-label="Sessions"
        // While SessionBay is away this is the last that is known.
        className={cn(scrolls ? 'min-h-0 flex-1 overflow-y-auto overscroll-contain px-2 pb-2' : '-mx-1', daemonStatus === 'down' && 'opacity-60')}
        {...keys}
        {...holds}
      >
        {pinned && <PinnedTitle pinned={pinned} isPhone={isPhone} onMinimize={minimize} />}
        {sections.map(sectionOf)}
        {isEmpty && (
          <div className="flex flex-col items-center gap-3 px-4 py-7 text-center text-sm text-muted-foreground">
            <p>{where ? `Nothing runs ${where}.` : 'Nothing is running.'}</p>
            {where && (
              <>
                <Button variant="outline" size="sm" className="gap-2 text-foreground" disabled={chosen && !chosen.online} onClick={() => onNew(chosen?.key)}>
                  <Play aria-hidden="true" className="h-4 w-4" />
                  {chosen ? 'Start one there' : 'Start one'}
                </Button>
                <Button variant="ghost" size="sm" onClick={clear}>
                  Show all
                </Button>
              </>
            )}
          </div>
        )}
        {!snapshot && <p className="px-2.5 py-4 text-sm text-muted-foreground">Loading…</p>}
        {rowMenu.menu}
      </div>
      {ending && <EndSessionsDialog {...ending} sessions={source.sessions} serverOf={serverOf} onClose={() => setEnding(null)} onToast={toast} />}
    </div>
  )
}
