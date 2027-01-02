import { useRouterState } from '@tanstack/react-router'
import { PanelLeftOpen, Play } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/button'
import { SheetTrigger } from '@/components/ui/sheet'
import { SessionList } from './SessionList'
import { SidebarSheet } from './SidebarSheet'

/** The same roster in a sheet on screens where the sidebar has no room. */
export function PhoneSessions({ onNew }: { onNew: (server?: string, group?: string) => void }) {
  const [open, setOpen] = useState(false)
  const href = useRouterState({ select: (s) => s.location.href })
  useEffect(() => setOpen(false), [href])

  const launch = (server?: string, group?: string) => {
    setOpen(false)
    onNew(server, group)
  }
  return (
    <SidebarSheet phone open={open} onOpenChange={setOpen} trigger={
      <SheetTrigger asChild>
        <Button data-phone-sessions variant="outline" size="sm" className="min-tap-44 shrink-0 gap-1.5 px-2.5">
          <PanelLeftOpen aria-hidden="true" className="size-4" />
          Sessions
        </Button>
      </SheetTrigger>
    }>
      <div className="flex min-h-0 flex-1 flex-col border-t border-border [@media(max-height:32rem)]:flex-none [@media(max-height:32rem)]:[&_[data-session-list]]:overflow-visible">
        <SessionList isPhone inDrawer onNew={launch} />
      </div>
      <div className="shrink-0 border-t border-border p-3">
        <Button className="min-tap-44 w-full gap-2" onClick={() => launch()}>
          <Play aria-hidden="true" className="size-4" />
          New session
        </Button>
      </div>
    </SidebarSheet>
  )
}
