import { Link } from '@tanstack/react-router'
import { Fold } from '@/components/Fold'
import type { Session } from '@/api/types'
import { modeName } from '@/lib/permissionModes'
import { isShell, kindOf } from '@/lib/sessionKind'
import { formatTime } from '@/lib/relativeTime'
import { cn } from '@/lib/utils'

/** SessionMetadata keeps what is rarely read about a session one click away, and names the
 *  part that tells sessions apart. */
export function SessionMetadata({ session }: { session: Session }) {
  return (
    <Fold label={`Details: ${kindOf(session)}`}>
      {() => (
        <div className="glass rounded-2xl p-4">
          <div className="grid grid-cols-1 md:grid-cols-2 gap-3 text-sm">
            <Field label="name" value={session.name} />
            <Field label="id" value={session.id} mono />
            {!isShell(session) && <Field label="agent" value={session.agent} mono />}
            {!isShell(session) && <Field label="harness" value={session.harness} mono />}
            {session.model && <Field label="model" value={session.model} mono />}
            {session.effort && <Field label="effort" value={session.effort} mono />}
            {!isShell(session) && <Field label="mode" value={modeName(session.harness, session.permission_mode)} />}
            <Field label="cwd" value={session.cwd} mono />
            <Field label="tmux session" value={session.tmux_session} mono />
            {session.ticket_key && <Field label="ticket" value={session.ticket_key} mono />}
            {session.recovery && <Field label="after a reboot" value={session.recovery} />}
            {session.parent_id && (
              <div className="flex items-center gap-2">
                <span className="text-muted-foreground">started by:</span>
                <Link to="/sessions/$sessionId" params={{ sessionId: session.parent_id }} className="underline-offset-2 hover:underline">
                  its parent session
                </Link>
              </div>
            )}
            <Field label="created" value={formatTime(session.created_at)} />
            <Field label="updated" value={formatTime(session.updated_at)} />
          </div>
        </div>
      )}
    </Fold>
  )
}

function Field({ label, value, mono }: { label: string; value: string; mono?: boolean }) {
  return (
    <div className="flex items-center gap-2 min-w-0">
      <span className="text-muted-foreground shrink-0">{label}:</span>
      {/* The title gives the whole value where it is cut off. */}
      <span className={cn('truncate', mono && 'font-mono')} title={value}>{value}</span>
    </div>
  )
}
