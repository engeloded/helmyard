import { useState } from 'react'
import { moveSession } from '@/api/client'
import type { Session } from '@/api/types'
import { DialogError } from '@/components/DialogError'
import { GroupField } from '@/components/GroupField'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useDialogAction } from '@/hooks/useDialogAction'
import { AUTOMATIC, groupChoices, groupError, joinOf } from '@/lib/groups'
import { serverOf, splitRef } from '@/lib/serverRef'
import { sessionLabel } from '@/lib/sessionName'
import { useShell } from '@/routes/shellContext'

const fieldClass = 'min-tap-44 w-full rounded-lg border border-input bg-background px-3 py-2 text-base text-foreground md:text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50'

interface Props {
  session: Session
  /** The other server that it runs on. */
  serverName?: string
  onClose: () => void
  onSuccess?: () => void
  returnFocus?: HTMLElement | null
}

/** Puts a session in another group of its server, or in none. */
export function MoveGroupDialog({ session, serverName, onClose, onSuccess, returnFocus }: Props) {
  const { snapshot } = useShell()
  const groups = groupChoices(snapshot, serverOf(session.id))
  const current = session.group_key ? splitRef(session.group_key).id : ''
  const [choice, setChoice] = useState(() => (groups.some(({ key }) => key === current) ? { ...AUTOMATIC, key: current } : AUTOMATIC))
  const { pending, error, clearError, run, onOpenChange } = useDialogAction(onClose)
  const join = joinOf(choice)

  const move = () =>
    run(async () => {
      if (join === null) return
      try {
        await moveSession(session.id, join)
      } catch (failure) {
        throw groupError(failure, serverName ?? 'this machine')
      }
      onSuccess?.()
      onClose()
    })

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent
        onCloseAutoFocus={(event) => {
          if (!returnFocus?.isConnected) return
          event.preventDefault()
          returnFocus.focus()
        }}
      >
        <DialogHeader>
          <DialogTitle>Move to group</DialogTitle>
          <DialogDescription>
            Choose the group of <span className="text-foreground">{sessionLabel(session)}</span>
            {serverName && ` on ${serverName}`}. Sessions that it started move with it.
          </DialogDescription>
        </DialogHeader>
        <form
          className="space-y-3"
          onSubmit={(event) => {
            event.preventDefault()
            void move()
          }}
        >
          <GroupField className={fieldClass} groups={groups} value={choice} onChange={(next) => { clearError(); setChoice(next) }} hasNone disabled={pending} />
          <DialogError title="Could not move the session" error={error} />
          <DialogFooter>
            <Button type="button" variant="outline" className="min-tap-44" onClick={onClose} disabled={pending}>Cancel</Button>
            <Button type="submit" className="min-tap-44" disabled={pending || join === null}>{pending ? 'Moving…' : 'Move'}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
