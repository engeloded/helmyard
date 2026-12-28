import type { RemoteStatus } from '@/api/remote'
import { Button } from '@/components/ui/button'

/** The address that is set up, and whether the daemon runs with it. */
export function AddressNow({ status, busy, focusChange, onChange, onRemove }: { status: RemoteStatus; busy: boolean; focusChange: boolean; onChange: () => void; onRemove: () => void }) {
  return (
    <div className="space-y-3">
      <div>
        <p className="break-all font-mono text-[13px]">{status.origin}</p>
        <p className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
          {status.in_force ? 'In force. Your own proxy or tunnel leads it to this Helmyard.' : `Saved, not in force yet: Helmyard has to restart.${status.restart.how ? ` ${status.restart.how}.` : ''}`}
        </p>
        {status.unproven && <p className="mt-1 text-xs">No check has found this Helmyard there. Open the address yourself before you scan a code for it.</p>}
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
