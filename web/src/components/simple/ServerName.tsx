import { Server, ServerOff } from 'lucide-react'
import type { ListServer } from '@/hooks/useSessionSource'
import { cn } from '@/lib/utils'

/** The name of a server, always in words. */
export function ServerName({ server, className }: { server: ListServer; className?: string }) {
  const Icon = server.online ? Server : ServerOff
  return (
    <span className={cn('inline-flex min-w-0 items-center gap-1 text-xs font-normal text-muted-foreground', className)} title={server.name}>
      <Icon aria-hidden="true" className="h-3 w-3 shrink-0" />
      <span className="sr-only">on </span>
      <span className="truncate">{server.name}</span>
    </span>
  )
}
