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
import { killSession } from '../api/client'
import { isShell } from '../lib/sessionKind'
import type { Session } from '../api/types'

interface Props {
  session: Session
  /** The other server that it runs on. */
  serverName?: string
  open: boolean
  onClose: () => void
  onToast: (msg: { title: string; description?: string; variant?: 'default' | 'destructive' | 'warning' }) => void
  // onSuccess fires once after a successful kill mutation, BEFORE onClose. The
  // Session detail page uses it to refetch the metadata row so the state Badge
  // (dead) and timestamps reflect the kill. (Kill on a live session transitions
  // to dead, which has no terminal anyway, so this does NOT reset noTerminal —
  // resume is the meaningful terminal-reset case.)
  onSuccess?: () => void
}

export function KillDialog({ session, serverName, open, onClose, onToast, onSuccess }: Props) {
  const { pending: loading, error, run, onOpenChange } = useDialogAction(onClose)

  const handleKill = () =>
    run(async () => {
      const res = await killSession(session.id)
      if (res.outcome === 'accepted-pending') {
        onToast({ title: 'Termination pending', description: `${res.session.name} is now ${res.session.state}`, variant: 'warning' })
      } else {
        onToast({ title: 'Session killed', description: `${res.session.name} is now ${res.session.state}` })
      }
      onSuccess?.()
      onClose()
    })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Kill Session</DialogTitle>
          <DialogDescription>
            {isShell(session) ? 'End the shell and all that runs in ' : 'End the agent and the terminal of '}
            <span className="text-foreground">{session.name}</span>
            {serverName && ` on ${serverName}`} — {session.cwd}.{' '}
            {isShell(session) ? 'Resume then opens a new shell in this folder.' : 'The conversation is kept and can be resumed.'}
          </DialogDescription>
        </DialogHeader>
        <DialogError title="Kill failed" error={error} />
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={loading}>Cancel</Button>
          <Button variant="destructive" onClick={() => { void handleKill() }} disabled={loading}>
            {loading ? 'Killing…' : 'Kill'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
