import { useState } from 'react'
import type { ServerStatus } from '@/api/servers'
import { AddServer } from '@/components/servers/AddServer'
import { RemoveServerDialog } from '@/components/servers/RemoveServerDialog'
import { ServerUpdate } from '@/components/servers/ServerUpdate'
import { serverTrouble } from '@/components/ServerLabel'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useShell } from '@/routes/shellContext'

const STATES: Record<ServerStatus['state'], string> = { online: 'Connected', connecting: 'Connecting', offline: 'Offline', attention: 'Needs you' }

/** On the Settings page: the Helmyards that this one is connected to, how each connection stands, and
 *  how to add one. */
export function ServersPanel() {
  const { servers, selfName = '', retryServer, toast } = useShell()
  const [removing, setRemoving] = useState<ServerStatus>()
  return (
    <>
      <section aria-label="Connected servers">
        <h3 className="mb-1.5 px-1.5 text-sm font-medium text-muted-foreground">Connected servers</h3>
        {servers === undefined && <p className="animate-pulse px-1.5 py-4 text-sm text-muted-foreground">Loading…</p>}
        {servers?.length === 0 && (
          <p className="glass rounded-[1.375rem] p-4 text-sm text-muted-foreground">None yet. The sessions of a connected server show in this app beside those of {selfName || 'this server'}.</p>
        )}
        {servers && servers.length > 0 && (
          <ul className="glass divide-y divide-border rounded-[1.375rem]">
            {servers.map((server) => (
              <ServerItem key={server.key} server={server} onRetry={() => retryServer?.(server.key)} onRemove={() => setRemoving(server)} />
            ))}
          </ul>
        )}
      </section>
      <AddServer selfName={selfName} />
      {removing && <RemoveServerDialog server={removing} selfName={selfName} onToast={toast} onRemoved={() => retryServer?.(removing.key) /* which reads the list again */} onClose={() => setRemoving(undefined)} />}
    </>
  )
}

function ServerItem({ server, onRetry, onRemove }: { server: ServerStatus; onRetry: () => void; onRemove: () => void }) {
  const { name, address, state, version, update, alerts } = server
  const isOnline = state === 'online'
  const trouble = serverTrouble(server)
  return (
    <li data-server-item={server.key} className="space-y-2 px-4 py-3 text-sm">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <div className="min-w-0 flex-1 basis-48">
          <p className="flex min-w-0 items-center gap-2 font-semibold">
            <span className="truncate">{name}</span>
            <Badge variant={isOnline && !update ? 'secondary' : 'warning'} className="shrink-0 text-[11px]">
              {isOnline && update ? 'Look only' : STATES[state]}
            </Badge>
          </p>
          <p className="truncate text-xs text-muted-foreground">
            <span className="font-mono">{address}</span>
            {version && ` · Helmyard ${version}`}
          </p>
        </div>
        <div className="flex gap-2">
          {(state === 'offline' || state === 'attention') && (
            <Button variant="outline" size="sm" className="min-tap-44" aria-label={`Try ${name} again`} onClick={onRetry}>
              Try again
            </Button>
          )}
          <Button variant="outline" size="sm" className="min-tap-44" aria-label={`Remove ${name}`} onClick={onRemove}>
            Remove…
          </Button>
        </div>
      </div>
      {trouble && (
        <p role="status" className="break-words text-muted-foreground">
          {trouble}
        </p>
      )}
      {isOnline && alerts === false && (
        <p className="break-words text-muted-foreground">Its bell is off, so you do not hear of its questions here. Turn on “alerts.browser” in the Settings of {name}.</p>
      )}
      {isOnline && update === 'there' && <ServerUpdate server={server} />}
    </li>
  )
}
