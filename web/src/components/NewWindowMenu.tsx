import { AppWindow, ChevronDown } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { appWindows, openInNewWindow, useNewWindows } from '@/lib/newWindow'
import { useMediaQuery } from '@/lib/useMediaQuery'
import { cn } from '@/lib/utils'
import { useShell } from '@/routes/shellContext'

/** NewWindowMenu opens another window of the whole app or of the editor. It is in the header of the
 *  installed app only, which has no tabs and no address bar to do this with. */
export function NewWindowMenu({ narrow = false }: { /** The header is full: the icon alone below lg. */ narrow?: boolean }) {
  const { healthz } = useShell()
  const can = useNewWindows()
  const installed = useMediaQuery('(display-mode: standalone)')
  if (!can || !installed) return null
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="sm" className="min-tap-44 gap-1.5 px-2 text-muted-foreground" title="New window">
          <AppWindow aria-hidden="true" className="h-5 w-5" />
          <span className={cn(narrow && 'max-lg:sr-only')}>New window</span>
          <ChevronDown aria-hidden="true" className="h-3.5 w-3.5" />
        </Button>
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
