import type { RemoteStatus, RemoteWay } from '@/api/remote'
import { WayChoice } from '@/components/remote/WayChoice'

interface Props {
  /** None while it is asked for, or when that failed. */
  status?: RemoteStatus
  failure?: string
  way: RemoteWay | ''
  onChange: (way: RemoteWay | '') => void
}

/** Whether a phone or another computer is to reach SessionBay. It only notes the way: setting an address up
 *  restarts the daemon, so the guided steps of the Settings do that after the setup. */
export function DevicesStep({ status, failure, way, onChange }: Props) {
  if (failure) return <p className="break-words">The remote access could not be read: {failure.replace(/\.+$/, '')}. Go on, and set it up later under Settings &gt; Remote access.</p>
  if (!status) return <p className="animate-pulse text-muted-foreground">Looking at the remote access…</p>
  if (status.way !== '') {
    return (
      <p className="break-words">
        An address is set up already: <code className="break-all font-mono text-[13px]">{status.origin}</code>. Settings &gt; Remote access has it.
      </p>
    )
  }
  if (status.problem) return <p className="break-words">The address that was set up is not used: {status.problem.replace(/\.+$/, '')}. Settings &gt; Remote access says more.</p>
  return (
    <div className="space-y-3">
      <p>Do you want to use SessionBay from a phone or another computer? Nothing is set up here: after Finish, the next page takes you through it.</p>
      <WayChoice ways={status.ways} way={way} busy={false} onChange={onChange} onNone={() => onChange('')} />
    </div>
  )
}
