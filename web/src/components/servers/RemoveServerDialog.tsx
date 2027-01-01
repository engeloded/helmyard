import { useState } from 'react'
import { removeServer } from '@/api/client'
import type { ServerStatus } from '@/api/servers'
import { DialogError } from '@/components/DialogError'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useDialogAction } from '@/hooks/useDialogAction'
import type { ToastFn } from '@/routes/shellContext'

interface RemoveServerDialogProps {
  server: ServerStatus
  onToast: ToastFn
  onRemoved: () => void
  onClose: () => void
}

/** Asks before a connection is ended for good, and says what is left to do on the other server. */
export function RemoveServerDialog({ server: { key, name, state, own_ssh: ownSSH }, onToast, onRemoved, onClose }: RemoveServerDialogProps) {
  const { pending, error, run, onOpenChange } = useDialogAction(onClose)
  // The other server could not be told.
  const [isLeft, setIsLeft] = useState(false)
  const remove = () =>
    run(async () => {
      const { left } = await removeServer(key)
      onRemoved()
      if (!left) {
        setIsLeft(true)
        return
      }
      onToast({ title: `${name} was removed` })
      onClose()
    })
  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{isLeft ? `${name} was removed here` : `Remove ${name}?`}</DialogTitle>
          <DialogDescription>
            {isLeft ? (
              <>The private key was deleted here. The other server could not confirm removal. Its administrator can clear the remaining authorization for this connection from ~/.ssh/authorized_keys.</>
            ) : ownSSH ? (
              <>This ends the connection. Sessions on {name} keep running, and you can add it again. It uses your own SSH setup, so nothing was written there and nothing is left.</>
            ) : (
              <>
                This ends the connection and deletes its key. Sessions on {name} keep running, and you can add it again.
                {state === 'online' ? ' SessionBay will try to remove its authorization on the other server.' : <> While it is offline, its authorization stays in ~/.ssh/authorized_keys on the other server.</>}
              </>
            )}
          </DialogDescription>
        </DialogHeader>
        <DialogError title="The server was not removed" error={error} />
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={pending}>
            {isLeft ? 'Close' : 'Cancel'}
          </Button>
          {!isLeft && (
            <Button variant="destructive" onClick={() => void remove()} disabled={pending}>
              {pending ? 'Removing…' : 'Remove'}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
