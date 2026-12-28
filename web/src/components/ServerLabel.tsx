import { Server } from 'lucide-react'
import type { ServerStatus } from '@/api/servers'
import { plural } from '@/lib/plural'
import { formatRelative } from '@/lib/relativeTime'
import { serverOf } from '@/lib/serverRef'
import { cn } from '@/lib/utils'
import { useShell } from '@/routes/shellContext'

/** Why a server cannot be used now, '' when it can. */
export function serverTrouble({ name, state, problem, seen_at: seen, update, garbled, left_out: leftOut }: ServerStatus): string {
  if (state === 'connecting') return `Connecting to ${name}…`
  if (state !== 'online') return `${name} is ${state === 'attention' ? 'not connected and needs you' : 'offline'}${seen ? `, last seen ${formatRelative(seen)}` : ''}.${problem ? ` ${problem}` : ''}`
  if (garbled) return `${name} sent a list of sessions that makes no sense. What you see of it is from before.`
  if (update) return `Helmyard ${update === 'there' ? `on ${name}` : 'here'} is too old for the other one. Until it is updated, you can look at what runs there and change nothing.`
  if (leftOut) return `${name} has ${plural(leftOut, 'session')} of a kind that this Helmyard does not know. Update this one to see ${leftOut === 1 ? 'it' : 'them'}.`
  return ''
}

/** ServerLabel names the server of a session or group. Without other servers it is nothing. */
export function ServerLabel({ of, className }: { of: string; className?: string }) {
  const { servers, selfName } = useShell()
  return <ServerTag server={serverOf(of)} servers={servers} selfName={selfName} className={className} />
}

interface ServerTagProps {
  /** The key of the server, '' for this one. */
  server: string
  servers?: ServerStatus[]
  selfName?: string
  className?: string
}

/** The same outside of the pages. */
export function ServerTag({ server: key, servers = [], selfName, className }: ServerTagProps) {
  if (servers.length === 0) return null
  const server = servers.find((s) => s.key === key)
  const name = key ? (server?.name ?? key) : (selfName || 'this server')
  const isAway = key !== '' && server?.state !== 'online'
  return (
    <span data-server={key} className={cn('inline-flex min-w-0 max-w-48 items-center gap-1 text-xs font-normal text-muted-foreground', className)}>
      <Server aria-hidden="true" className="h-3 w-3 shrink-0" />
      <span className="sr-only">on </span>
      <span className="truncate">{name}</span>
      {isAway && <span className="shrink-0">(offline)</span>}
    </span>
  )
}
