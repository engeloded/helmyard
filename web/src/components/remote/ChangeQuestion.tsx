import type { RemoteWay } from '@/api/remote'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'

const WORDS = {
  unproven: { title: 'Save without the check?', more: 'If you know that the address is right, you can save it all the same.', yes: 'Save anyway' },
  leave: { title: 'Lose this page’s address?', more: 'You would go on at another address, or on the machine that runs Helmyard.', yes: 'Go ahead' },
}

/** There the address is Helmyard's own work, and most often only the certificate is late. */
const TAILSCALE_UNPROVEN = 'A new certificate can take a minute: cancel and set up again, or save the address all the same.'

const CLOUDFLARE = {
  unproven: { ...WORDS.unproven, more: 'A new name can take some minutes: cancel and set up again later, or save the address all the same.' },
  // The address may stay, and only its rule change.
  leave: { ...WORDS.leave, title: 'This page may be cut off', more: 'If it is, go on at another address, or on the machine that runs Helmyard.' },
}

/** What the daemon refused until the user says yes. */
export function ChangeQuestion({ reason, way, says, onYes, onNo }: { reason: keyof typeof WORDS; way?: RemoteWay; says: string; onYes: () => void; onNo: () => void }) {
  const words = (way === 'cloudflare' ? CLOUDFLARE : WORDS)[reason]
  const { title, yes } = words
  const more = reason === 'unproven' && way === 'tailscale' ? TAILSCALE_UNPROVEN : words.more
  return (
    <Dialog open onOpenChange={(open) => !open && onNo()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription className="[overflow-wrap:anywhere]">
            {says.charAt(0).toUpperCase() + says.slice(1)}. {more}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" className="min-tap-44" onClick={onNo}>
            Cancel
          </Button>
          <Button variant={reason === 'leave' ? 'destructive' : 'default'} className="min-tap-44" onClick={onYes}>
            {yes}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
