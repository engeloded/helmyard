import { ServerOff } from 'lucide-react'
import { awayServers, ServersAwayNote } from '@/components/ServersAway'
import { Button } from '@/components/ui/button'
import { serverTrouble } from '@/components/ServerLabel'
import { useAway } from '@/hooks/useAway'
import { serverOf } from '@/lib/serverRef'
import { isQuestion } from '@/lib/sessionState'
import { useShell } from '@/routes/shellContext'

interface ServerFilterProps {
  /** The key of the only server to show, '' for this one and null for all. */
  only: string | null
  onOnly: (server: string | null) => void
}

/** ServerFilter narrows the page to one server, and says what is wrong with one. Why a server is away it
 *  says only where that server is the chosen one; for all, its button has the mark.
 *  What waits on a server that is not shown keeps its count here. */
export function ServerFilter({ only, onOnly }: ServerFilterProps) {
  const { servers = [], selfName, snapshot } = useShell()
  const isAway = useAway()
  if (servers.length === 0) return null
  const choices = [{ key: null, name: 'All' }, { key: '', name: selfName || 'This server' }, ...servers]
  const waiting = (key: string | null) => (key === null ? 0 : (snapshot?.needs_you.filter((wait) => isQuestion(wait) && serverOf(wait.key) === key && !isAway(wait.key)).length ?? 0))
  const away = new Set(awayServers(servers).map(({ key }) => key))
  const troubles = servers.filter(({ key, state }) => state === 'online' && (only === null || only === key)).map((server) => ({ key: server.key, text: serverTrouble(server) })).filter(({ text }) => text)
  return (
    <div className="space-y-2">
      <div role="group" aria-label="Servers" className="flex flex-wrap gap-1.5">
        {choices.map(({ key, name }) => (
          <Button key={key ?? 'all'} size="sm" variant={only === key ? 'secondary' : 'ghost'} className="min-tap-44 h-8 max-w-full gap-1.5 px-3 text-xs" aria-pressed={only === key} onClick={() => onOnly(key)}>
            {key !== null && away.has(key) && <ServerOff aria-label="offline" role="img" className="h-3.5 w-3.5 shrink-0" />}
            <span className="truncate">{name}</span>{' '}
            {waiting(key) > 0 && <span className="shrink-0 text-warning-foreground">{waiting(key)} waiting</span>}
          </Button>
        ))}
      </div>
      {only !== null && <ServersAwayNote of={only} />}
      {troubles.map(({ key, text }) => (
        <p key={key} role="status" className="break-words px-1.5 text-sm text-muted-foreground">{text}</p>
      ))}
    </div>
  )
}
