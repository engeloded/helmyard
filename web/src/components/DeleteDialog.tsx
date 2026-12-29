import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from './ui/dialog'
import { DialogError } from './DialogError'
import { Button } from './ui/button'
import { useDialogAction } from '../hooks/useDialogAction'
import { deleteSession } from '../api/client'
import { APIError, type Session } from '../api/types'

/** The reasons of a refusal that say the session is not as this page last read it. */
const CHANGED = ['not_dead', 'state_changed', 'stopping', 'starting', 'busy']

interface Props {
  session: Session
  /** The other server that it ran on. */
  serverName?: string
  open: boolean
  onClose: () => void
  onToast: (msg: { title: string; description?: string; variant?: 'default' | 'destructive' | 'warning' }) => void
  // onSuccess fires once after a successful delete mutation, BEFORE onClose —
  // mirrors EndSessionDialog's onSuccess so callers can drop/refetch the now-gone row.
  onSuccess?: () => void
  // onConflict refreshes stale lifecycle state without claiming that the row
  // was deleted. It is intentionally separate from the success callback.
  onConflict?: () => void
}

export function DeleteDialog({ session, serverName, open, onClose, onToast, onSuccess, onConflict }: Props) {
  const { pending: loading, error, run, onOpenChange } = useDialogAction(onClose)

  const handleDelete = () =>
    run(async () => {
      try {
        await deleteSession(session.id)
      } catch (e) {
        if (!(e instanceof APIError) || !CHANGED.includes(e.body.reason ?? '')) throw e
        onToast({
          title: e.body.state === 'stopping' ? 'Session is stopping' : 'Session changed',
          description: e.body.error ?? 'Refresh the session before deleting it.',
          variant: 'warning',
        })
        onConflict?.()
        onClose()
        return
      }
      onToast({ title: 'Session deleted', description: `${session.name} was removed` })
      onSuccess?.()
      onClose()
    })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Delete Session</DialogTitle>
          <DialogDescription>
            Permanently remove <span className="text-foreground">{session.name}</span>
            {serverName && ` on ${serverName}`} — {session.cwd}.
            It cannot be resumed afterwards.
          </DialogDescription>
        </DialogHeader>
        <DialogError title="Delete failed" error={error} />
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={loading}>Cancel</Button>
          <Button variant="destructive" onClick={() => { void handleDelete() }} disabled={loading}>
            {loading ? 'Deleting…' : 'Delete'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
