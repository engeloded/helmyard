import { AppWindow } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import { appWindows, openInNewWindow, useNewWindows } from '@/lib/newWindow'
import { useShell } from '@/routes/shellContext'

/** NewWindowMenu opens another window of the whole app or of the editor, from the header when space allows.
 *  The installed app has no other way to do this; from a browser's tab it is another tab. */
export function NewWindowMenu() {
  const { healthz } = useShell()
  const can = useNewWindows()
  if (!can) return null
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
