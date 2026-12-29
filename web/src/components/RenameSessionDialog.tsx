import { useState } from 'react'
import { updateSessionLabel } from '@/api/client'
import type { Session } from '@/api/types'
import { DialogError } from '@/components/DialogError'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { useDialogAction } from '@/hooks/useDialogAction'
import { sessionLabel } from '@/lib/sessionName'

export function RenameSessionDialog({ session, serverName, onClose, onSuccess, returnFocus }: {
  session: Session
  serverName?: string
  onClose: () => void
  onSuccess: () => void
  returnFocus?: HTMLElement | null
}) {
  const [draft, setDraft] = useState(session.label ?? '')
  const { pending, error, run, onOpenChange } = useDialogAction(onClose)
  const changed = draft !== (session.label ?? '')

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent onCloseAutoFocus={(event) => {
        if (!returnFocus?.isConnected) return
        event.preventDefault()
        returnFocus.focus()
      }}>
        <DialogHeader>
          <DialogTitle>Rename session</DialogTitle>
          <DialogDescription>
            Set a name for {sessionLabel(session)}{serverName && ` on ${serverName}`}. Clear the field to use its default name.
          </DialogDescription>
        </DialogHeader>
        <form className="grid gap-4" onSubmit={(event) => {
          event.preventDefault()
          if (pending || !changed) return
          void run(async () => {
            await updateSessionLabel(session.id, draft)
            onSuccess()
            onClose()
          })
        }}>
          <Input aria-label="Session name" value={draft} readOnly={pending} onChange={(event) => setDraft(event.target.value)} />
          <DialogError title="Rename failed" error={error} />
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose} disabled={pending}>Cancel</Button>
            <Button type="submit" disabled={pending || !changed}>{pending ? 'Saving…' : 'Save'}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
