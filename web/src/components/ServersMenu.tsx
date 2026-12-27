import { ExternalLink, Server } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import { newTab } from '@/lib/servers'
import { useShell } from '@/routes/shellContext'

/** ServersMenu links to the other Helmyards that the configuration names. */
export function ServersMenu() {
  const servers = useShell().healthz?.servers ?? []
  if (servers.length === 0) return null
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Tip label="Other servers">
          <Button variant="ghost" size="icon" className="min-tap-44 text-muted-foreground" aria-label="Other servers">
            <Server aria-hidden="true" className="h-5 w-5" />
          </Button>
        </Tip>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="max-h-[70vh] max-w-80 overflow-y-auto">
        {servers.map(({ name, url }) => (
          <DropdownMenuItem key={name} asChild className="min-tap-44">
            <a href={url} {...newTab} className="flex-col !items-start">
              <span className="max-w-full truncate">{name}</span>
              <span className="max-w-full truncate text-xs text-muted-foreground">{url}</span>
            </a>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** The same links as rows of the sheet that a phone has for them. */
export function ServerRows() {
  const servers = useShell().healthz?.servers ?? []
  if (servers.length === 0) return null
  return (
    <nav aria-label="Other servers" className="max-h-[40dvh] overflow-y-auto py-2">
      <p aria-hidden="true" className="px-4 pt-1 text-xs text-muted-foreground">
        Other servers
      </p>
      {servers.map(({ name, url }) => (
        <a key={name} href={url} {...newTab} className="flex min-h-11 items-center justify-between gap-3 px-4 py-2 text-sm">
          <span className="min-w-0 truncate">{name}</span>
          <ExternalLink aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
        </a>
      ))}
    </nav>
  )
}
