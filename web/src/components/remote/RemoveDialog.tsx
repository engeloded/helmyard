import type { RefObject } from 'react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'

interface Props {
  /** "" for a record that cannot be read. */
  origin: string
  /** It also stands in allowed_origins, so it stays. */
  alsoAllowed: boolean
  after: RefObject<HTMLHeadingElement | null>
  onRemove: () => void
  onClose: () => void
}

export function RemoveDialog({ origin, alsoAllowed, after, onRemove, onClose }: Props) {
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
              : `Devices that use ${origin || 'that address'} lose their connection. Your proxy or tunnel is not changed.`}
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
