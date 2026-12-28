import type { RefObject } from 'react'
import type { RemoteWay } from '@/api/remote'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'

interface Props {
  /** "" for a record that cannot be read. */
  origin: string
  way: RemoteWay | ''
  /** It also stands in allowed_origins, so it stays. */
  alsoAllowed: boolean
  after: RefObject<HTMLHeadingElement | null>
  onRemove: () => void
  onClose: () => void
}

export function RemoveDialog({ origin, way, alsoAllowed, after, onRemove, onClose }: Props) {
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
            {alsoAllowed
              ? `${origin} also stands under Network, so devices keep reaching Helmyard there.`
              : `Devices that use ${origin || 'that address'} lose their connection. ${way === 'tailscale' ? '' : 'Your proxy or tunnel is not changed.'}`}
            {way === 'tailscale' && ' Helmyard takes away the Tailscale entry that it made. The rest of Tailscale stays as it is.'}
          </DialogDescription>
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
