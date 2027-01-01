import type { ReactNode } from 'react'
import type { RemoteLeftover } from '@/api/remote'
import type { ToastFn } from '@/routes/shellContext'
import { CopyCommand } from '@/components/ui/copy-command'

/** The leftovers of one way, under what is said of them. */
export function LeftoverList({ leftovers, toast, children }: { leftovers: RemoteLeftover[]; toast: ToastFn; children: ReactNode }) {
  if (leftovers.length === 0) return null
  return (
    <>
      <p>{children}</p>
      {leftovers.map((one) => (
        <div key={one.command} className="space-y-1">
          <p className="break-all font-mono text-[13px]">{one.origin}</p>
          <p className="text-xs text-muted-foreground">By hand, on the machine that runs SessionBay:</p>
          <CopyCommand command={one.command} toast={toast} />
        </div>
      ))}
    </>
  )
}
