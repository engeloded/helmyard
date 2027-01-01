import type { SetupInfo } from '@/api/setup'
import { ListenFields, ListenOverride, ListenWaits } from '@/components/settings/ListenFields'
import { NetworkWarning } from '@/components/settings/NetworkWarning'
import { isLoopback, readListen, type Listen } from '@/lib/listen'

export function ListenStep({ info, listen, onChange }: { info: SetupInfo; listen: Listen; onChange: (next: Listen) => void }) {
  const now = readListen(info.listen.address)
  if (info.listen.by !== '') {
    return (
      <div className="space-y-3 text-sm">
        <ListenOverride info={info} />
        {!isLoopback(now.host) && <NetworkWarning />}
      </div>
    )
  }
  return (
    <div className="space-y-2 text-sm">
      <ListenWaits info={info} />
      <p>Who can open SessionBay in a browser?</p>
      <ListenFields listen={listen} network={info.listen.network} port={now.port} onChange={onChange} />
    </div>
  )
}
