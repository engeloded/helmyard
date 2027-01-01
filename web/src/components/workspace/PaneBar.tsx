import { useRouterState } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { usePanePlace } from '@/hooks/usePane'
import { askCommand } from '@/lib/workspace/ask'
import { pageOf } from '@/lib/workspace/names'
import { PaneControls, usePaneDrag } from './PaneControls'
import { SplitMenu } from './SplitMenu'

/** A lone pane gets a Back row when it has somewhere to go. The tab already names it. */
export function PaneBar({ back }: { back: ReactNode }) {
  const href = useRouterState({ select: (s) => s.location.href })
  const { many } = usePanePlace()
  const drag = usePaneDrag()
  if (!many) {
    return <header data-pane-bar className="flex h-[2.625rem] shrink-0 items-center border-b border-border bg-background px-3 empty:hidden">{back}</header>
  }
  const { name, icon: Icon } = pageOf(href)
  return (
    <header data-pane-bar {...drag} className="relative z-10 flex h-[2.625rem] shrink-0 items-center gap-1 border-b border-border bg-background pl-3 pr-1.5">
      {back}
      <Icon aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1 truncate pl-1 text-sm font-semibold">{name}</span>
      <SplitMenu />
      <PaneControls onCommand={askCommand} />
    </header>
  )
}
