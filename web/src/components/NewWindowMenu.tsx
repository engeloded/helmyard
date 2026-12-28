import { AppWindow } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import { appWindows, openInNewWindow, useNewWindows } from '@/lib/newWindow'
import { useMediaQuery } from '@/lib/useMediaQuery'
import { useShell } from '@/routes/shellContext'

/** A window with no tabs and no address bar. In full screen the installed app is no longer "standalone". */
const NO_TABS = '(display-mode: standalone), (display-mode: fullscreen), (display-mode: minimal-ui), (display-mode: window-controls-overlay)'

/** NewWindowMenu opens another window of the whole app or of the editor. It is in the header only where
 *  the browser shows no tabs to do this with, which is mostly the installed app. */
export function NewWindowMenu() {
  const { healthz } = useShell()
  const can = useNewWindows()
  const hasNoTabs = useMediaQuery(NO_TABS)
  if (!can || !hasNoTabs) return null
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Tip label="New window">
          <Button variant="ghost" size="icon" className="min-tap-44 text-muted-foreground" aria-label="New window">
            <AppWindow aria-hidden="true" className="h-5 w-5" />
          </Button>
        </Tip>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {appWindows(healthz).map(({ name, path }) => (
          <DropdownMenuItem key={name} className="min-tap-44" onSelect={() => openInNewWindow(path)}>
            {name}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
