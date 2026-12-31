import type { RefObject } from 'react'
import type { RemoteLeftover, RemoteWay } from '@/api/remote'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Cleanup } from './Cleanup'

interface Props {
  /** "" for a record that cannot be read. */
  origin: string
  way: RemoteWay | ''
  /** It also stands in allowed_origins, so it stays. */
  alsoAllowed: boolean
  after: RefObject<HTMLHeadingElement | null>
  /** The entry of Tailscale that SessionBay cannot take away now. */
  outOfReach?: RemoteLeftover
  onRemove: () => void
  onClose: () => void
}

export function RemoveDialog({ origin, way, alsoAllowed, after, outOfReach, onRemove, onClose }: Props) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        onCloseAutoFocus={(event) => {
          // The button that opened this may be gone by now.
          event.preventDefault()
          after.current?.focus()
        }}
      >
        <DialogHeader>
          <DialogTitle>Remove the address?</DialogTitle>
          <DialogDescription className="[overflow-wrap:anywhere]">
            {alsoAllowed && way !== 'cloudflare'
              ? `${origin} also stands under Network, so devices keep reaching SessionBay there.`
              : `Devices that use ${origin || 'that address'} lose their connection. ${way === 'other' || way === '' ? 'Your proxy or tunnel is not changed.' : ''}`}
            {way === 'tailscale' && !outOfReach && ' SessionBay takes away the Tailscale entry that it made. The rest of Tailscale stays as it is.'}
            {way === 'cloudflare' && ' SessionBay takes away the tunnel that it made.'}
          </DialogDescription>
          {outOfReach && (
            <p className="text-sm [overflow-wrap:anywhere]">
              The Tailscale entry stays. This computer has another name or account there now, so nobody gets to {outOfReach.origin}. With the old one it works again: turn it off then with{' '}
              <code className="font-mono text-[13px]">{outOfReach.command}</code>.
            </p>
          )}
          {way === 'cloudflare' && <Cleanup origin={origin} />}
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" className="min-tap-44" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="destructive" className="min-tap-44" onClick={onRemove}>
            Remove
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
