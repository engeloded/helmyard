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
import { resumeSession } from '../api/client'
import { isShell } from '../lib/sessionKind'
import type { Session } from '../api/types'

interface Props {
  session: Session
  open: boolean
  onClose: () => void
  onToast: (msg: { title: string; description?: string; variant?: 'default' | 'destructive' | 'warning' }) => void
  // onSuccess fires once after a successful resume mutation, BEFORE the dialog
  // closes. The Session detail page uses it to
  // refetch the metadata row (the state Badge runtime/timestamps go stale
  // otherwise) and to reset the noTerminal latch so the terminal section
  // re-mounts and attaches to the new tmux session.
  onSuccess?: () => void
}

export function ResumeDialog({ session, open, onClose, onToast, onSuccess }: Props) {
  const { pending: loading, error, run, onOpenChange } = useDialogAction(onClose)

  const handleResume = () =>
    run(async () => {
      await resumeSession(session.id)
      // The command to attach in another terminal is behind Attach.
      onToast({ title: 'Session resumed' })
      onSuccess?.()
      onClose()
    })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="md:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Resume Session</DialogTitle>
          <DialogDescription>
            <span className="text-foreground">{session.name}</span> — {session.cwd}
            {isShell(session) && '. A new shell opens in this folder: the variables and programs of the old one are gone.'}
          </DialogDescription>
        </DialogHeader>

        <DialogError title="Resume failed" error={error} />
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={loading}>Cancel</Button>
          <Button onClick={() => { void handleResume() }} disabled={loading}>
            {loading ? 'Resuming…' : 'Resume'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
