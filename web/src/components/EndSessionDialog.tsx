import { useEffect, useRef, useState, type RefObject } from 'react'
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
  /** The other server that it runs on. */
  serverName?: string
  open: boolean
  onClose: () => void
  onToast: (msg: { title: string; description?: string; variant?: 'default' | 'destructive' | 'warning' }) => void
  /** Called once after the daemon took the request, before onClose, also when this is gone by then. `ended` is false while it is
   *  still ending the session. */
  onSuccess?: (ended: boolean) => void
  /** Where the focus goes after it, when what had it before is gone, such as an item of a menu. */
  returnFocus?: RefObject<HTMLElement | null>
}

export function EndSessionDialog({ session, serverName, open, onClose, onToast, onSuccess, returnFocus }: Props) {
  // It has no trigger of its own that Radix could give the focus back to.
  const [opener] = useState(() => document.activeElement)
  // A kill that is answered after this is gone must not close the question that is open by then.
  const shown = useRef(true)
  useEffect(() => {
    shown.current = true
    return () => { shown.current = false }
  }, [])
  const { pending: loading, error, run, onOpenChange } = useDialogAction(onClose)

  const handleKill = () =>
    run(async () => {
      const res = await killSession(session.id)
      const ended = res.outcome !== 'accepted-pending'
      if (ended) {
        onToast({ title: 'Session ended', description: `${sessionLabel(session)} is now ${res.session.state}` })
      } else {
        const why = res.reason ? `: ${res.reason}` : ''
        onToast({ title: 'Session is stopping', description: `${sessionLabel(session)} is now ${res.session.state}${why}`, variant: 'warning' })
      }
      onSuccess?.(ended)
      if (shown.current) onClose()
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
          <DialogTitle>End session</DialogTitle>
          <DialogDescription>
            {isShell(session) ? 'End the shell and all that runs in ' : 'End the agent and the terminal of '}
            <span className="text-foreground">{sessionLabel(session)}</span>
            {serverName && ` on ${serverName}`} — {session.cwd}.{' '}
            {isShell(session) ? 'Resume then opens a new shell in this folder.' : 'The conversation is kept and can be resumed.'}
          </DialogDescription>
        </DialogHeader>
        <DialogError title="Could not end session" error={error} />
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={loading}>Cancel</Button>
          <Button variant="destructive" onClick={() => { void handleKill() }} disabled={loading}>
            {loading ? 'Ending…' : 'End session'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
