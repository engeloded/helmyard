import { usePageTitle } from '@/hooks/usePageTitle'
import { useSessionSource } from '@/hooks/useSessionSource'
import type { WorkspaceDesk } from '@/lib/workspace/desk'
import { useTitles } from '@/lib/workspace/frames'
import { nameOfPane } from '@/lib/workspace/names'
import { focusedPane } from '@/lib/workspace/state'
import { useWorkspaceState } from '@/lib/workspace/store'
import { Stage } from './Stage'
import { TabBar } from './TabBar'

/** Workspace is the window once it has had more than one page: the tabs, and the panes of the tab in view. */
export function Workspace({ desk, onNew }: { desk: WorkspaceDesk; onNew: () => void }) {
  const ws = useWorkspaceState()
  const { sessions } = useSessionSource()
  const titles = useTitles()
  const nameOf = (id: number) => nameOfPane(ws.panes[id].href, titles[id], sessions)
  const inUse = focusedPane(ws)
  usePageTitle(titles[inUse] ?? nameOf(inUse))
  return (
    <div data-workspace className="flex min-h-0 flex-1 flex-col">
      <TabBar ws={ws} sessions={sessions} desk={desk} />
      <main id="main-content" tabIndex={-1} className="flex min-h-0 flex-1 flex-col outline-none">
        <Stage ws={ws} desk={desk} nameOf={nameOf} onNew={onNew} />
      </main>
    </div>
  )
}
