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

/** On the Settings page: the SessionBays that this one is connected to, how each connection stands, and
 *  how to add one. */
export function ServersPanel() {
  const { servers, refreshServers, retryServer, toast } = useShell()
  const [removing, setRemoving] = useState<ServerStatus>()
  return (
    <>
      <section aria-label="Connected servers">
        <div className="mb-1.5 flex flex-wrap items-center justify-between gap-2 px-1.5">
          <h3 className="text-sm font-semibold">Connected servers</h3>
          <AddServer />
        </div>
        {servers === undefined && <p className="animate-pulse px-1.5 py-4 text-sm text-muted-foreground">Loading…</p>}
        {servers?.length === 0 && (
          <p className="glass rounded-[1.375rem] p-4 text-sm text-muted-foreground">No servers yet. Add one to see its sessions here.</p>
        )}
        {servers && servers.length > 0 && (
          <ul className="glass divide-y divide-border rounded-[1.375rem]">
            {servers.map((server) => (
              <ServerItem key={server.key} server={server} onRetry={() => retryServer?.(server.key)} onRemove={() => setRemoving(server)} />
            ))}
          </ul>
        )}
      </section>
      {removing && <RemoveServerDialog server={removing} onToast={toast} onRemoved={() => refreshServers?.()} onClose={() => setRemoving(undefined)} />}
    </>
  )
}

function ServerItem({ server, onRetry, onRemove }: { server: ServerStatus; onRetry: () => void; onRemove: () => void }) {
  const { name, address, state, version, update, alerts, missing_hooks: missingHooks } = server
  const isOnline = state === 'online'
  const trouble = serverTrouble(server)
  const missing = [missingHooks?.includes('claude') && 'Claude Code', missingHooks?.includes('codex') && 'Codex'].filter(Boolean).join(' and ')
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
            {version && ` · SessionBay ${version}`}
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
        <p className="break-words text-muted-foreground">Its bell is off. On {name}, turn on “Alerts in the open page” under Settings → Notifications.</p>
      )}
      {isOnline && missing && (
        <p className="break-words text-muted-foreground">When {name} connected, hooks were missing for {missing}. Check Settings → Hooks on that server to enable agent alerts.</p>
      )}
      {isOnline && update === 'there' && <ServerUpdate server={server} />}
    </li>
  )
}
