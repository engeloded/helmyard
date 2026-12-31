import type { RemoteWay } from '@/api/remote'
import { refusalNext } from '@/lib/remoteRefusal'
import type { ToastFn } from '@/routes/shellContext'
import { cloudflareNext } from './cloudflareNext'
import { CopyCommand } from '@/components/ui/copy-command'

interface Props {
  says: string
  reason?: string
  /** What the user runs so that it works the next time. The daemon has it in its sentence as well. */
  command?: string
  way?: RemoteWay
  toast: ToastFn
}

/** Why something was not done, and what the user does next. */
export function Refusal({ says, reason, command, way, toast }: Props) {
  const next = way === 'cloudflare' ? cloudflareNext(reason) : refusalNext(reason, way)
  return (
    <div
      role="alert"
      // The button that was pressed can be far below, on a phone.
      ref={(shown) => shown?.scrollIntoView?.({ block: 'nearest' })}
      className="space-y-2 rounded-md border border-destructive/50 bg-destructive/10 px-3 py-2 [overflow-wrap:anywhere]"
    >
      {/* The command stands below, where it can be copied. */}
      <p className="text-destructive-text">{command ? says.replace(`: ${command}`, '.') : says}</p>
      {next && <p>{next}</p>}
      {command && <CopyCommand command={command} toast={toast} />}
    </div>
  )
}
