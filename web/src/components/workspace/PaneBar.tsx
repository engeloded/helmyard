import { useRouterState } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { usePanePlace } from '@/hooks/usePane'
import { askCommand } from '@/lib/workspace/ask'
import { pageOf } from '@/lib/workspace/names'
import { PaneControls } from './PaneControls'
import { SplitMenu } from './SplitMenu'

/** PaneBar is the line over a page that has no header of its own. One that is alone in its tab needs
 *  none: the tab says what it is. */
export function PaneBar({ back }: { back: ReactNode }) {
  const href = useRouterState({ select: (s) => s.location.href })
  const { many } = usePanePlace()
  if (!many) return null
  const { name, icon: Icon } = pageOf(href)
  return (
    <header data-pane-bar className="relative z-10 flex h-[2.625rem] shrink-0 items-center gap-1 border-b border-border bg-background pl-3 pr-1.5">
      {back}
      <Icon aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1 truncate pl-1 text-sm font-semibold">{name}</span>
      <SplitMenu />
      <PaneControls onCommand={askCommand} />
    </header>
  )
}
