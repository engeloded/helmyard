import type { LinkProps } from '@tanstack/react-router'
import { Code, GitPullRequest, Globe, History, House, ListChecks, MonitorDot, SlidersHorizontal } from 'lucide-react'
import type { Healthz } from '@/api/types'

// The app's destinations, which the dock shows. `satisfies` keeps the literal types, so that a wrong path does not compile.
export interface NavItem {
  label: string
  /** For where there is room for little. */
  short?: string
  to: LinkProps['to']
  // Match prefix so a nested route (e.g. /sessions/:id) still highlights its
  // parent. The Dashboard uses exact match (it is the root).
  match: 'exact' | 'prefix'
  // Pages outside `to` that are reached from here, so they highlight it too.
  owns?: string
  icon: typeof MonitorDot
  /** There only when the daemon has tasks. */
  needsTasks?: true
  /** There only while the pull requests of GitHub are read. */
  needsGithub?: true
  /** There only when VS Code is installed. */
  needsEditor?: true
  /** There only when Browser can open on this device. */
  needsBrowser?: true
  /** Not in the dock of a touch screen, where there is room for a few only. */
  notInReach?: true
}

export const NAV_ITEMS = [
  { label: 'Overview', to: '/', match: 'exact', icon: House },
  { label: 'History', to: '/history', match: 'exact', icon: History, notInReach: true },
  { label: 'Pull requests', short: 'PRs', to: '/pulls', match: 'exact', icon: GitPullRequest, needsGithub: true },
  { label: 'Tasks', to: '/tasks', match: 'prefix', icon: ListChecks, needsTasks: true },
  { label: 'Editor', to: '/editor', match: 'exact', icon: Code, needsEditor: true },
  { label: 'Browser', to: '/browser', match: 'exact', icon: Globe, needsBrowser: true, notInReach: true },
  { label: 'Settings', to: '/settings', match: 'prefix', icon: SlidersHorizontal },
] as const satisfies readonly NavItem[]

/** Whether the daemon has a source of tickets. */
export const hasTasks = (healthz: Healthz | null) => !!healthz?.tasks && healthz.tasks !== 'off'

/** The destinations to show, which the daemon's configuration and what is installed decide. */
export const navItems = (healthz: Healthz | null, canBrowse = false) =>
  NAV_ITEMS.filter(
    (item: NavItem) =>
      (!item.needsTasks || hasTasks(healthz)) && (!item.needsGithub || healthz?.github === 'on') &&
      (!item.needsEditor || !!healthz?.editor?.installed) && (!item.needsBrowser || canBrowse),
  )

/** With more pages than this a dock needs more room: a phone's has none for Resume, and beside the
 *  controls of a header its words need a wider window. */
export const FEW_PAGES = 3

// Exact for '/', a prefix that ends with a segment otherwise.
export function isActive(pathname: string, item: NavItem): boolean {
  if (item.owns && pathname.startsWith(item.owns)) return true
  if (item.match === 'exact') {
    return pathname === item.to
  }
  // Prefix match, but the parent must own the segment boundary so "/" does not
  // accidentally prefix-match "/sessions".
  if (item.to === '/') return pathname === '/'
  return pathname === item.to || pathname.startsWith(item.to + '/')
}
