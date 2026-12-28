import { useAway } from '@/hooks/useAway'
import { useEffect, useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { CircleCheck, AppWindow, ArrowDown, History, LayoutGrid, Moon, PanelLeft, Play, RotateCcw, Server, Settings2, Sparkles, SquareTerminal, Sun, SunMoon, MessageCircleQuestion } from 'lucide-react'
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
import { openServer } from '@/lib/servers'
import { inOrder, arrange } from '@/lib/sessionOrder'
import { sidebarChoice, useSidebar } from '@/lib/sidebar'
import { useLayout, viewChoice } from '@/lib/view'
import { navItems } from '@/routes/Nav'
import { isQuestion, LOOKS, questionsOf, viewOf } from '@/lib/sessionState'
import { useShell } from '@/routes/shellContext'
import { useOpenSession } from './useOpenSession'
import { useSessionSource } from './useSessionSource'
import { startersOf, useAgents, useQuickStart } from './useQuickStart'

/** How long typing must pause before the daemon is asked. */
const SEARCH_DELAY_MS = 200
const ENDED_SHOWN = 6
/** How many projects are offered before the user types. */
const PROJECTS_SHOWN = 2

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
  const { snapshot, healthz, servers = [], selfName } = useShell()
  const serverName = (ref: string) => (servers.length === 0 ? '' : (servers.find((s) => s.key === serverOf(ref))?.name ?? selfName ?? ''))
  const { theme, mode, setTheme } = useTheme()
  const ended = useEnded(query.trim())
  const projects = useProjects()
  const starters = startersOf(useAgents())
  const quick = useQuickStart()
  const windows = useNewWindows()

  const open = (sessionId: string, chat = false) => void navigate({ to: '/sessions/$sessionId', params: { sessionId }, search: chat ? { view: 'chat' } : {} })
  const iconOf = (s: Session) => (isShell(s) ? SquareTerminal : Sparkles)
  const isAway = useAway()
  const waits = (snapshot?.needs_you ?? []).filter((wait) => wait.ledger_id && !isAway(wait.key))
  const waiting = new Set(waits.map((wait) => wait.ledger_id))
  const waitItem = ({ key, ledger_id, name, message, in_terminal }: Wait, urgent: boolean): PaletteItem => ({
    id: `wait ${key}`, section: urgent ? 'Needs you' : 'Finished', label: name, hint: [serverName(key), message].filter(Boolean).join(': '), icon: urgent ? MessageCircleQuestion : CircleCheck, ...(urgent && { urgent }), run: () => open(ledger_id!, !in_terminal),
  })
  const asking = questionsOf(snapshot)
  const dark = mode === 'dark'

  // The simple view goes from one session to another, so the open one is not among the choices there.
  const layout = useLayout()
  const sidebar = useSidebar()
  const source = useSessionSource()
  const opened = useOpenSession()
  const here = layout === 'full' ? undefined : opened
  const order = inOrder(arrange(source))
  const next = order[(order.findIndex((item) => item.ref === here) + 1) % order.length]
  const simple: PaletteItem[] = [
    ...(layout !== 'full' && next && next.ref !== here
      ? [{ id: 'next', section: 'Actions', label: 'Next session', hint: sessionLabel(next.session), words: 'switch list', icon: ArrowDown, run: () => open(next.ref) }]
      : []),
    ...(layout === 'sidebar' && sidebar.fits
      ? [{ id: 'sidebar', section: 'Actions', label: sidebar.isOpen ? 'Collapse the sidebar' : 'Open the sidebar', words: 'expand hide', icon: PanelLeft, run: () => sidebarChoice.set(sidebar.isOpen ? 'collapsed' : 'open') }]
      : []),
    layout === 'full'
      ? { id: 'view', section: 'Actions', label: 'Switch to the simple view', words: 'sidebar look', icon: PanelLeft, run: () => viewChoice.set('simple') }
      : { id: 'view', section: 'Actions', label: 'Switch to the full view', words: 'look', icon: LayoutGrid, run: () => viewChoice.set('full') },
  ]

  return [
    ...waits.filter((wait) => wait.ledger_id !== here && isQuestion(wait)).map((wait) => waitItem(wait, true)),
    ...waits.filter((wait) => wait.ledger_id !== here && !isQuestion(wait) && !asking.has(wait.ledger_id!)).map((wait) => waitItem(wait, false)),
    ...(snapshot?.sessions ?? [])
      .filter((s) => !waiting.has(s.id) && s.id !== here)
      .map((s): PaletteItem => ({ id: `live ${s.id}`, section: 'Live', label: sessionLabel(s), hint: [LOOKS[viewOf(s, undefined, isAway(s.id))].label, kindOf(s), folderName(s.cwd), serverName(s.id)].filter(Boolean).join(', '), words: `${wordsOf(s)} ${serverName(s.id)}`, icon: iconOf(s), run: () => open(s.id) })),
    { id: 'new', section: 'Actions', label: 'New session…', hint: 'Choose the agent, the folder and the first message', words: 'start launch', icon: Play, run: onNew },
    { id: 'resume', section: 'Actions', label: 'Resume a conversation…', hint: 'Any past one of Claude or Codex on this machine', words: 'continue past old', icon: RotateCcw, run: onResume },
    ...(windows ? appWindows(healthz) : []).map(({ name, path }): PaletteItem => ({
      id: `window ${name}`, section: 'Actions', label: `New ${name === 'Editor' ? 'editor' : name} window`, words: 'open another', icon: AppWindow, run: () => openInNewWindow(path),
    })),
    ...(healthz?.servers ?? []).map(({ name, url }): PaletteItem => ({
      id: `server ${name}`, section: 'Servers', label: name, hint: url, words: 'switch open other helmyard', icon: Server, href: url, run: () => openServer(url),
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
    ...navItems(healthz).map((nav): PaletteItem => ({ id: `page ${nav.to}`, section: 'Go to', label: nav.label, words: 'page', icon: nav.icon, run: () => void navigate({ to: nav.to }) })),
    ...simple,
    { id: 'theme', section: 'Actions', label: dark ? 'Switch to light mode' : 'Switch to dark mode', words: 'theme look', icon: dark ? Sun : Moon, run: () => setTheme(dark ? 'light' : 'dark') },
    ...(theme === 'system' ? [] : [{ id: 'theme-system', section: 'Actions', label: 'Follow the light and dark mode of the system', words: 'theme look automatic', icon: SunMoon, hidden: true, run: () => setTheme('system') } satisfies PaletteItem]),
    ...SECTIONS.map(({ id, title, groups, words }): PaletteItem => ({
      id: `settings ${id}`, section: 'Settings', label: title, words: `${groups.flatMap((group) => [group.title, ...group.keys]).join(' ').replaceAll('_', ' ')} ${words ?? ''}`, icon: Settings2, hidden: true, run: () => void navigate({ to: '/settings/$section', params: { section: id } }),
    })),
    { id: 'settings of the agents', section: 'Settings', label: 'Agents’ own settings', words: 'claude codex mcp instructions model', icon: Settings2, hidden: true, run: () => void navigate({ to: '/settings/$section', params: { section: 'agents' }, hash: OWN_SETTINGS }) },
    { id: 'setup', section: 'Settings', label: 'Open the setup', words: 'hooks first run', icon: Settings2, hidden: true, run: () => void navigate({ to: '/setup' }) },
  ]
}
