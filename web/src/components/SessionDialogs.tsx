import { useState } from 'react'
import { AttachDialog } from '@/components/AttachDialog'
import { DeleteDialog } from '@/components/DeleteDialog'
import { KillDialog } from '@/components/KillDialog'
import { ResumeDialog } from '@/components/ResumeDialog'
import type { SessionActionHandlers } from '@/components/SessionActions'
import type { ServerStatus } from '@/api/servers'
import { useLeaveEnded } from '@/hooks/useToList'
import type { Session } from '@/api/types'
import { serverOf } from '@/lib/serverRef'
import type { ToastFn } from '@/routes/shellContext'

type Kind = 'resume' | 'attach' | 'kill' | 'delete'

export type ActionsOf = (session: Session) => SessionActionHandlers

/** useSessionDialogs gives each row of a list its actions, and the one dialog that is open.
 *  It stands apart from the rows, so that it stays while its row moves or goes. */
export function useSessionDialogs(toast: ToastFn, onChanged: () => void, servers: ServerStatus[] = []) {
  const [open, setOpen] = useState<{ kind: Kind; session: Session } | null>(null)
  const close = () => setOpen(null)
  const leave = useLeaveEnded()
  const actionsOf: ActionsOf = (session) => ({
    onResume: () => setOpen({ kind: 'resume', session }),
    onAttach: () => setOpen({ kind: 'attach', session }),
    onKill: () => setOpen({ kind: 'kill', session }),
    onDelete: () => setOpen({ kind: 'delete', session }),
  })
  const common = open && { session: open.session, open: true, onClose: close, onToast: toast }
  const serverName = open ? servers.find((s) => s.key === serverOf(open.session.id))?.name : undefined
  const dialog = common && (
    <>
      {open.kind === 'resume' && <ResumeDialog {...common} onSuccess={onChanged} />}
      {open.kind === 'attach' && <AttachDialog {...common} serverName={serverName} />}
      {open.kind === 'kill' && (
        <KillDialog
          {...common}
          serverName={serverName}
          onSuccess={(ended) => {
            onChanged()
            if (ended) leave(open.session.id)
          }}
        />
      )}
      {open.kind === 'delete' && <DeleteDialog {...common} serverName={serverName} onSuccess={onChanged} onConflict={onChanged} />}
    </>
  )
  return { actionsOf, dialog }
}
