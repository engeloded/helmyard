import type { RemoteWay } from '@/api/remote'
import { refusalNext } from '@/lib/remoteRefusal'
import type { ToastFn } from '@/routes/shellContext'
import { cloudflareNext } from './cloudflareNext'
import { CopyCommand } from '@/components/ui/copy-command'
import { Alert } from '@/components/ui/alert'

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
    <Alert
      size="compact"
      // The button that was pressed can be far below, on a phone.
      ref={(shown) => shown?.scrollIntoView?.({ block: 'nearest' })}
      className="space-y-2 text-foreground"
    >
      {/* The command stands below, where it can be copied. */}
      <p className="text-destructive-text">{command ? says.replace(`: ${command}`, '.') : says}</p>
      {next && <p>{next}</p>}
      {command && <CopyCommand command={command} toast={toast} />}
    </Alert>
  )
}
