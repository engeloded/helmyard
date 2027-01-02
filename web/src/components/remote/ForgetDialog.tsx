import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'

/** `where` is where what is forgotten stays. */
export function ForgetDialog({ where, onForget, onClose }: { where: string; onForget: () => void; onClose: () => void }) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Forget what is left?</DialogTitle>
          <DialogDescription>SessionBay stops listing it. What you have not taken away by hand stays {where}.</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" className="min-tap-44" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="destructive" className="min-tap-44" onClick={onForget}>
            Forget
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
