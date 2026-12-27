import { Server, ServerOff } from 'lucide-react'
import { useSessionSource, type ListServer } from '@/hooks/useSessionSource'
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

/** The server of one session; nothing while there is only one. */
export function ServerOfSession({ sessionRef }: { sessionRef: string }) {
  const { servers, sessions } = useSessionSource()
  const key = sessions.find((item) => item.ref === sessionRef)?.server
  const server = servers.find((one) => one.key === key)
  return servers.length > 1 && server ? <ServerName server={server} className="max-w-40" /> : null
}
