import { AppWindow, Code, Columns2, GitPullRequest, Globe, History, House, ListChecks, MonitorDot, SlidersHorizontal, SquareTerminal, type LucideIcon } from 'lucide-react'
import type { ListedSession } from '@/hooks/useSessionSource'
import { folderName } from '@/lib/folderName'
import { isBlocked } from '@/lib/sessionOrder'
import { sessionLabel } from '@/lib/sessionName'
import { folderOf, pathOf, sessionOf } from './address'
import type { Tab, Workspace } from './state'
import { leavesOf } from './tree'

export interface PageName {
  name: string
  icon: LucideIcon
}

const PAGES: [RegExp, PageName][] = [
  [/^\/$/, { name: 'Overview', icon: House }],
  [/^\/sessions\/?$/, { name: 'Sessions', icon: MonitorDot }],
  [/^\/sessions\//, { name: 'Session', icon: SquareTerminal }],
  [/^\/history/, { name: 'History', icon: History }],
  [/^\/tasks/, { name: 'Tasks', icon: ListChecks }],
  [/^\/pulls/, { name: 'Pull requests', icon: GitPullRequest }],
  [/^\/editor/, { name: 'Editor', icon: Code }],
  [/^\/browser\/?$/, { name: 'Browser', icon: Globe }],
  [/^\/settings/, { name: 'Settings', icon: SlidersHorizontal }],
  [/^\/setup/, { name: 'Setup', icon: SlidersHorizontal }],
]

/** What a page is called by its address alone. */
export function pageOf(href: string): PageName {
  if (href === '') return { name: 'New pane', icon: Columns2 }
  const page = PAGES.find(([path]) => path.test(pathOf(href)))?.[1] ?? { name: 'SessionBay', icon: AppWindow }
  const folder = folderOf(href)
  return folder ? { ...page, name: `${folderName(folder)} · editor` } : page
}

/** What the page in a pane is called: a session by its name now, and one that is not in the live list by
 *  the title that its page has. */
export function nameOfPane(href: string, title: string | undefined, sessions: readonly ListedSession[]): string {
  const ref = sessionOf(href)?.ref
  if (!ref) return pageOf(href).name
  const live = sessions.find((item) => item.ref === ref)
  return live ? sessionLabel(live.session) : (title ?? 'Session')
}

/** Whether an agent in one of its panes cannot go on without the user. */
export function tabWaits(ws: Workspace, tab: Tab, sessions: readonly ListedSession[]): boolean {
  const blocked = new Set(sessions.filter(isBlocked).map((item) => item.ref))
  return leavesOf(tab.tree).some((id) => blocked.has(sessionOf(ws.panes[id].href)?.ref ?? ''))
}
