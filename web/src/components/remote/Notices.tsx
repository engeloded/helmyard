import type { ReactNode } from 'react'
import type { RemoteStatus } from '@/api/remote'

/** What opening an address gives away, and what saving it will need. */
export function Notices({ status, id, children }: { status: RemoteStatus; id?: string; children?: ReactNode }) {
  const servers = status.connected_servers
  return (
    <div id={id} className="space-y-1 text-xs text-muted-foreground">
      {children}
      <p>Whoever logs in at the address can run programs on this computer as you. On a computer of an employer, you need its permission.</p>
      {servers > 0 && <p>A login here also reaches your {servers === 1 ? 'connected server' : `${servers} connected servers`}.</p>}
      {!status.restart.available && status.restart.how && <p className="[overflow-wrap:anywhere]">SessionBay cannot restart itself here. After saving: {status.restart.how}.</p>}
    </div>
  )
}

/** Said while an address that is set up is being changed. */
export function Replaces({ status, alsoAllowed }: { status: RemoteStatus; alsoAllowed: boolean }) {
  return (
    <p className="[overflow-wrap:anywhere]">
      This replaces {status.origin}{status.way === 'cloudflare' && ' and deletes its tunnel'}.
      {(!alsoAllowed || status.way === 'cloudflare') && ' Devices that use it lose their connection.'}
    </p>
  )
}
