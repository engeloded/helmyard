import { useEffect, useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { CircleCheck, AppWindow, ArrowDown, History, MonitorDot, Moon, PanelLeft, Play, RotateCcw, Settings2, Sparkles, SquareTerminal, Sun, SunMoon, MessageCircleQuestion } from 'lucide-react'
import { getHistory, getHome } from '@/api/client'
import type { Home, PastSession, Session, Wait } from '@/api/types'
import { useTheme } from '@/components/ui/theme-provider'
import { OWN_SETTINGS, SECTIONS } from '@/lib/config/sections'
import { folderName } from '@/lib/folderName'
import type { PaletteItem } from '@/lib/paletteItems'
import { formatRelative } from '@/lib/relativeTime'
import { isShell, kindOf } from '@/lib/sessionKind'
import { serverOf } from '@/lib/serverRef'
import { sessionLabel } from '@/lib/sessionName'
import { appWindows, openInNewWindow, useNewWindows } from '@/lib/newWindow'
import { arrange, inOrder, isBlocked, rosterView } from '@/lib/sessionOrder'
import { sidebarChoice, useSidebar } from '@/lib/sidebar'
import { useSidebarLayout } from '@/lib/view'
import { navItems } from '@/routes/Nav'
import { isQuestion, LOOKS, type SessionView } from '@/lib/sessionState'
import { useShell } from '@/routes/shellContext'
import { useOpenSession } from './useOpenSession'
import { useSessionSource, type ListedSession } from './useSessionSource'
import { useSteadyOrder } from './useSteadyOrder'
import { startersOf, useAgents, useQuickStart } from './useQuickStart'

/** How long typing must pause before the daemon is asked. */
const SEARCH_DELAY_MS = 200
const ENDED_SHOWN = 6
/** How many projects are offered before the user types. */
const PROJECTS_SHOWN = 2

/** Under these headings a row does not say how its session stands. */
const SAID_BY_HEADING: Partial<Record<SessionView, string>> = { running: 'Live', idle: 'Idle', away: 'Out of reach' }

const wordsOf = (s: Session) => [s.id, s.ticket_key, s.group_name, s.cwd, s.model, s.tmux_session].filter(Boolean).join(' ')

/** The ended sessions that the daemon finds, the last ones without a search. */
function useEnded(query: string): PastSession[] {
  const [found, setFound] = useState<PastSession[]>([])
  useEffect(() => {
    let left = false
    const ask = () =>
      getHistory({ state: 'dead', order: 'changed', limit: ENDED_SHOWN, ...(query && { q: query }) }).then(
        (list) => !left && setFound(list.items),
        () => !left && setFound([]), // the rest of the palette goes on without
      )
    const timer = setTimeout(() => void ask(), query ? SEARCH_DELAY_MS : 0)
    return () => {
      left = true
      clearTimeout(timer)
    }
  }, [query])
  return found
}

function useProjects(): Home['projects'] {
  const [projects, setProjects] = useState<Home['projects']>([])
  useEffect(() => {
    let left = false
    getHome().then(
      (home) => !left && setProjects(home.projects),
      () => {}, // as above
    )
    return () => {
      left = true
    }
  }, [])
  return projects
}

/** usePaletteItems is everything that the command palette offers. */
export function usePaletteItems(query: string, onNew: () => void, onResume: () => void): PaletteItem[] {
  const navigate = useNavigate()
  const { browser, healthz, servers = [], selfName } = useShell()
  const serverName = (ref: string) => (servers.length === 0 ? '' : (servers.find((s) => s.key === serverOf(ref))?.name ?? selfName ?? ''))
  const { theme, mode, setTheme, flip } = useTheme()
  const ended = useEnded(query.trim())
  const projects = useProjects()
  const starters = startersOf(useAgents())
  const quick = useQuickStart()
  const windows = useNewWindows()

  const open = (sessionId: string, chat = false) => void navigate({ to: '/sessions/$sessionId', params: { sessionId }, search: chat ? { view: 'chat' } : {} })
  const iconOf = (s: Session) => (isShell(s) ? SquareTerminal : Sparkles)
  const waitItem = ({ key, name, message, in_terminal }: Wait, ref: string, title: string, urgent: boolean): PaletteItem => ({
    id: `wait ${key}`, section: title, label: name, hint: [serverName(key), message].filter(Boolean).join(': '), icon: urgent ? MessageCircleQuestion : CircleCheck, ...(urgent && { urgent }), run: () => open(ref, !in_terminal),
  })
  const dark = mode === 'dark'

  // The palette offers other sessions, leaving out the open one.
  const hasSidebar = useSidebarLayout()
  const sidebar = useSidebar()
  const source = useSessionSource()
  const here = useOpenSession()
  const order = inOrder(arrange(source))
  // Each session under how it stands itself, not with its group: a search would scatter a group anyway.
  // Held from when the palette opens, so that no row moves away from under a finger or Enter.
  const sections = useSteadyOrder({ sessions: source.sessions.map((item) => ({ ...item, group: undefined })), outside: source.outside }, true, null)
  const next = order[(order.findIndex((item) => item.ref === here) + 1) % order.length]
  const navigation: PaletteItem[] = [
    ...(next && next.ref !== here
      ? [{ id: 'next', section: 'Actions', label: 'Next session', hint: sessionLabel(next.session), words: 'switch list', icon: ArrowDown, run: () => open(next.ref) }]
      : []),
    ...(hasSidebar && sidebar.fits
      ? [{ id: 'sidebar', section: 'Actions', label: sidebar.isOpen ? 'Collapse the sidebar' : 'Open the sidebar', words: 'expand hide', icon: PanelLeft, run: () => sidebarChoice.set(sidebar.isOpen ? 'collapsed' : 'open') }]
      : []),
    { id: 'page /sessions', section: 'Go to', label: 'Live sessions', words: 'page list all', icon: MonitorDot, run: () => void navigate({ to: '/sessions' }) },
  ]

  const sessionItem = (item: ListedSession, title: string, waits: boolean): PaletteItem => {
    const { ref, session: s, wait } = item
    const urgent = isBlocked(item)
    if (waits && wait) return waitItem(wait, ref, title, urgent)
    const view = rosterView(item)
    const state = SAID_BY_HEADING[view] === title ? '' : LOOKS[view].label
    return { id: `live ${ref}`, section: title, label: sessionLabel(s), hint: [state, kindOf(s), folderName(s.cwd), serverName(ref)].filter(Boolean).join(', '), words: `${wordsOf(s)} ${serverName(ref)} ${LOOKS[view].label}`, icon: iconOf(s), run: () => open(ref) }
  }

  return [
    ...sections.flatMap(({ title, waits, blocks, outside }) => [
      ...blocks.flatMap(({ items }) => items).filter(({ ref }) => ref !== here).map((item) => sessionItem(item, title, waits)),
      // One that is not in the list and has no page cannot be gone to.
      ...outside.flatMap(({ wait }) => (wait.ledger_id && wait.ledger_id !== here ? [waitItem(wait, wait.ledger_id, title, isQuestion(wait))] : [])),
    ]),
    { id: 'new', section: 'Actions', label: 'New session…', hint: 'Choose the agent, the folder and the first message', words: 'start launch', icon: Play, run: onNew },
    { id: 'resume', section: 'Actions', label: 'Resume a conversation…', hint: 'Any past one of Claude or Codex on this machine', words: 'continue past old', icon: RotateCcw, run: onResume },
    ...(windows ? appWindows(healthz) : []).map(({ name, path }): PaletteItem => ({
      id: `window ${name}`, section: 'Actions', label: `New ${name === 'Editor' ? 'editor' : name} window`, words: 'open another', icon: AppWindow, run: () => openInNewWindow(path),
    })),
    ...projects.flatMap((project, i) =>
      starters.map((starter): PaletteItem => ({
        id: `start ${starter.label} ${project.folder}`,
        section: 'Start in a project',
        label: `${starter.label} in ${project.name}`,
        hint: project.branch ?? project.folder,
        words: `start new open ${project.key ?? ''} ${project.folder}`,
        icon: starter.harness === 'shell' ? SquareTerminal : Sparkles,
        hidden: i >= PROJECTS_SHOWN,
        run: () => void quick.start(starter, project.folder),
      })),
    ),
    ...ended.map((s): PaletteItem => ({
      id: `ended ${s.id}`, section: 'Ended', label: sessionLabel(s), hint: `${folderName(s.cwd)}, ${formatRelative(s.end?.at ?? s.updated_at)}`, words: wordsOf(s), icon: History, found: true, run: () => open(s.id),
    })),
    ...(query.trim()
      ? [{ id: 'history', section: 'Ended', label: `Search the history for “${query.trim()}”`, icon: History, last: true, run: () => void navigate({ to: '/history', search: { q: query.trim() } }) }]
      : []),
    ...navItems(healthz, browser?.canBrowse).map((nav): PaletteItem => ({ id: `page ${nav.to}`, section: 'Go to', label: nav.label, words: 'page', icon: nav.icon, run: () => void navigate({ to: nav.to }) })),
    ...navigation,
    { id: 'theme', section: 'Actions', label: dark ? 'Switch to light mode' : 'Switch to dark mode', words: 'theme look', icon: dark ? Sun : Moon, run: flip },
    ...(theme === 'auto' ? [] : [{ id: 'theme-auto', section: 'Actions', label: 'Day and night by the time', words: 'theme look automatic', icon: SunMoon, hidden: true, run: () => setTheme('auto') } satisfies PaletteItem]),
    ...(theme === 'system' ? [] : [{ id: 'theme-system', section: 'Actions', label: 'Follow the light and dark mode of the system', words: 'theme look automatic', icon: SunMoon, hidden: true, run: () => setTheme('system') } satisfies PaletteItem]),
    ...SECTIONS.map(({ id, title, groups, words }): PaletteItem => ({
      id: `settings ${id}`, section: 'Settings', label: title, words: `${groups.flatMap((group) => [group.title, ...group.keys]).join(' ').replaceAll('_', ' ')} ${words ?? ''}`, icon: Settings2, hidden: true, run: () => void navigate({ to: '/settings/$section', params: { section: id } }),
    })),
    { id: 'settings of the agents', section: 'Settings', label: 'Agents’ own settings', words: 'claude codex mcp instructions model', icon: Settings2, hidden: true, run: () => void navigate({ to: '/settings/$section', params: { section: 'agents' }, hash: OWN_SETTINGS }) },
    { id: 'setup', section: 'Settings', label: 'Open the setup', words: 'hooks first run', icon: Settings2, hidden: true, run: () => void navigate({ to: '/setup' }) },
  ]
}
