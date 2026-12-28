import { useState } from 'react'
import { removeServer } from '@/api/client'
import type { ServerStatus } from '@/api/servers'
import { DialogError } from '@/components/DialogError'
import { peerName } from '@/components/servers/AddServer'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useDialogAction } from '@/hooks/useDialogAction'
import type { ToastFn } from '@/routes/shellContext'

interface RemoveServerDialogProps {
  server: ServerStatus
  selfName: string
  onToast: ToastFn
  onRemoved: () => void
  onClose: () => void
}

/** Asks before a connection is ended for good, and says what is left to do on the other server. */
export function RemoveServerDialog({ server: { key, name, state, own_ssh: ownSSH }, selfName, onToast, onRemoved, onClose }: RemoveServerDialogProps) {
  const { pending, error, run, onOpenChange } = useDialogAction(onClose)
  // The other server could not be told.
  const [isLeft, setIsLeft] = useState(false)
  const byHand = <code className="break-words font-mono text-foreground">helmyard peers remove {peerName(selfName)}</code>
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
              <>It could not be told. If a line for this connection is in ~/.ssh/authorized_keys there, it is of no use without the key, which is deleted. To take it out, run on {name}: {byHand}, or with the name or ID that <code className="font-mono text-foreground">helmyard peers</code> shows there.</>
            ) : ownSSH ? (
              <>This ends the connection. Sessions on {name} keep running, and you can add it again. It uses your own SSH setup, so nothing was written there and nothing is left.</>
            ) : (
              <>
                This ends the connection and deletes its key. Sessions on {name} keep running, and you can add it again.
                {state === 'online' ? ' The line in ~/.ssh/authorized_keys there is taken out too.' : <> It is not connected now, so the line in ~/.ssh/authorized_keys stays there. To take it out, run on {name}: {byHand}</>}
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
