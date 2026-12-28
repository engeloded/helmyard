import { useState, type RefObject } from 'react'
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
import { sessionLabel } from '../lib/sessionName'
import type { Session } from '../api/types'

interface Props {
  session: Session
  open: boolean
  onClose: () => void
  onToast: (msg: { title: string; description?: string; variant?: 'default' | 'destructive' | 'warning' }) => void
  /** Called once after the daemon took the request, before onClose. `ended` is false while it is
   *  still ending the session. */
  onSuccess?: (ended: boolean) => void
  /** Where the focus goes after it, when what had it before is gone, such as an item of a menu. */
  returnFocus?: RefObject<HTMLElement | null>
}

export function KillDialog({ session, open, onClose, onToast, onSuccess, returnFocus }: Props) {
  // It has no trigger of its own that Radix could give the focus back to.
  const [opener] = useState(() => document.activeElement)
  const { pending: loading, error, run, onOpenChange } = useDialogAction(onClose)

  const handleKill = () =>
    run(async () => {
      const res = await killSession(session.id)
      const ended = res.outcome !== 'accepted-pending'
      if (ended) {
        onToast({ title: 'Session killed', description: `${sessionLabel(session)} is now ${res.session.state}` })
      } else {
        const why = res.reason ? `: ${res.reason}` : ''
        onToast({ title: 'Termination pending', description: `${sessionLabel(session)} is now ${res.session.state}${why}`, variant: 'warning' })
      }
      onSuccess?.(ended)
      onClose()
    })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        onCloseAutoFocus={(event) => {
          const kept = opener !== document.body && opener?.isConnected
          const to = kept ? opener : returnFocus?.current
          if (!(to instanceof HTMLElement)) return
          event.preventDefault()
          to.focus()
        }}
      >
        <DialogHeader>
          <DialogTitle>Kill Session</DialogTitle>
          <DialogDescription>
            {isShell(session) ? 'End the shell and all that runs in ' : 'End the agent and the terminal of '}
            <span className="text-foreground">{sessionLabel(session)}</span> — {session.cwd}.{' '}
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
