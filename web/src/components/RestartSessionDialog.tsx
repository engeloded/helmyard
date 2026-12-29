import { useState } from 'react'
import { restartSession } from '@/api/client'
import type { Session } from '@/api/types'
import { DialogError } from '@/components/DialogError'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useDialogAction } from '@/hooks/useDialogAction'
import { sessionLabel } from '@/lib/sessionName'
import type { ToastFn } from '@/routes/shellContext'

export function RestartSessionDialog({ session, serverName, onClose, onToast, onSettled, returnFocus }: {
  session: Session
  serverName?: string
  onClose: () => void
  onToast: ToastFn
  onSettled: () => void
  returnFocus?: HTMLElement | null
}) {
  const [opener] = useState(() => document.activeElement)
  const { pending, error, run, onOpenChange } = useDialogAction(onClose)
  const restart = () => {
    const runID = session.restart_run_id
    if (pending || !runID) return
    void run(async () => {
      try {
        await restartSession(session.id, runID)
        onToast({ title: 'Session restarted', description: sessionLabel(session) })
        onClose()
      } finally {
        onSettled()
      }
    })
  }

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent onCloseAutoFocus={(event) => {
        const target = returnFocus ?? opener
        if (!(target instanceof HTMLElement) || target === document.body || !target.isConnected) return
        event.preventDefault()
        target.focus()
      }}>
        <DialogHeader>
          <DialogTitle>Restart session</DialogTitle>
          <DialogDescription>
            Restart the agent in {sessionLabel(session)}{serverName && ` on ${serverName}`}.
            The conversation continues in a new terminal. Commands running in the old terminal will end.
          </DialogDescription>
        </DialogHeader>
        <DialogError title="Restart failed" error={error} />
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={pending}>Cancel</Button>
          <Button onClick={restart} disabled={pending}>{pending ? 'Restarting…' : 'Restart'}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
