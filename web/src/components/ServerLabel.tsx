import { Server } from 'lucide-react'
import type { ServerStatus } from '@/api/servers'
import { plural } from '@/lib/plural'
import { formatRelative } from '@/lib/relativeTime'
import { serverOf } from '@/lib/serverRef'
import { cn } from '@/lib/utils'
import { useShell } from '@/routes/shellContext'

const browserProblems = new Map([
  ['host_key', 'the hub could not verify its SSH host key. Verify the key on the hub before trying again'],
  ['line_changed', 'its SSH authorization changed. Restore its restricted entry in ~/.ssh/authorized_keys, then try again'],
  ['not_running', 'SessionBay is not running on this server. Start its service and try again'],
])

/** Why a server cannot be used now, '' when it can. */
export function serverTrouble({ name, state, reason, problem: detail, version, seen_at: seen, update, garbled, left_out: leftOut }: ServerStatus): string {
  const problem = browserProblems.get(reason ?? '') ?? detail
  if (state === 'connecting') return `Connecting to ${name}…${problem ? ` Before: ${problem}${problem.endsWith('.') ? '' : '.'}` : ''}`
  if (state !== 'online') return `${name} is ${state === 'attention' ? 'not connected and needs you' : 'offline'}${problem ? `: ${problem}` : ''}${problem?.endsWith('.') ? '' : '.'}${seen ? ` Last seen ${formatRelative(seen)}.` : ''}`
  if (garbled) return `${name} sent a list of sessions that makes no sense. What you see of it is from before.`
  if (update) {
    const which = update === 'there' ? `SessionBay on ${name}${version ? ` (${version})` : ''} is too old for this one. Update it there` : `This SessionBay is too old for the one on ${name}${version ? ` (${version})` : ''}. Update this one`
    return `${which} to open and start sessions of ${name} here. Until then you only see what runs there and what waits for you.`
  }
  if (leftOut) return `${name} has ${plural(leftOut, 'session')} of a kind that this SessionBay does not know. Update this one to see ${leftOut === 1 ? 'it' : 'them'}.`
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
