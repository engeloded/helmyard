import type { RemoteStatus } from '@/api/remote'
import { Button } from '@/components/ui/button'
import { isClosed, sentence } from '@/lib/remote'

const LEADS = { tailscale: 'Tailscale', cloudflare: 'A tunnel of Cloudflare', other: 'Your own proxy or tunnel' }

function says(status: RemoteStatus) {
  if (!status.in_force) return `Saved, not in force yet: SessionBay has to restart.${status.restart.how ? ` ${sentence(status.restart.how)}` : ''}`
  if (isClosed(status)) return 'Closed: no device gets in by it.'
  if (status.warning) return 'Set up, but see above.'
  return `In force. ${LEADS[status.way || 'other']} leads it to this SessionBay.`
}

/** The address that is set up, and whether the daemon runs with it. */
export function AddressNow({ status, busy, focusChange, onChange, onRemove }: { status: RemoteStatus; busy: boolean; focusChange: boolean; onChange: () => void; onRemove: () => void }) {
  return (
    <div className="space-y-3">
      <div>
        <p className="break-all font-mono text-[13px]">{status.origin}</p>
        <p className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
          {says(status)}
        </p>
        {status.unproven && <p className="mt-1 text-xs">No check has found this SessionBay there. Open the address yourself before you scan a code for it.</p>}
      </div>
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" className="min-tap-44" disabled={busy} autoFocus={focusChange} onClick={onChange}>
          Change
        </Button>
        <Button variant="outline" className="min-tap-44" disabled={busy} onClick={onRemove}>
          Remove
        </Button>
      </div>
    </div>
  )
}
