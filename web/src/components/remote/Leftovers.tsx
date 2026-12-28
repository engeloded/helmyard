import { useState, type RefObject } from 'react'
import { LoaderCircle } from 'lucide-react'
import { clearLeftovers } from '@/api/client'
import type { RemoteLeftover } from '@/api/remote'
import { APIError } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { errorMessage } from '@/lib/errorMessage'
import type { ToastFn } from '@/routes/shellContext'
import { CopyCommand } from './CopyCommand'
import { Refusal } from './Refusal'

interface Props {
  leftovers: RemoteLeftover[]
  toast: ToastFn
  reload: () => void
  /** Takes the focus when this goes away with the button that held it. */
  after: RefObject<HTMLHeadingElement | null>
}

/** Entries of Tailscale that an earlier change could not take away. */
export function Leftovers({ leftovers, toast, reload, after }: Props) {
  const [busy, setBusy] = useState(false)
  const [asking, setAsking] = useState(false)
  const [failure, setFailure] = useState<{ says: string; reason?: string; command?: string }>()
  const clear = async (forget: boolean) => {
    setAsking(false)
    setBusy(true)
    setFailure(undefined)
    try {
      await clearLeftovers(forget)
      after.current?.focus()
    } catch (error) {
      setFailure({ says: errorMessage(error), ...(error instanceof APIError ? { reason: error.body.reason, command: error.body.command } : {}) })
    }
    setBusy(false)
    reload()
  }
  if (leftovers.length === 0) return null
  return (
    <div role="group" aria-label="Left behind" className="space-y-2 rounded-md border border-input px-3 py-2">
      <p className="font-semibold">Left behind</p>
      <p>Helmyard could not take away what it made Tailscale serve for an earlier address.</p>
      {leftovers.map((one) => (
        <div key={one.command} className="space-y-1">
          <p className="break-all font-mono text-[13px]">{one.origin}</p>
          <p className="text-xs text-muted-foreground">By hand, on the machine that runs Helmyard:</p>
          <CopyCommand command={one.command} toast={toast} />
        </div>
      ))}
      {failure && <Refusal says={failure.says} reason={failure.reason} command={failure.command} way="tailscale" toast={toast} />}
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" className="min-tap-44" disabled={busy} onClick={() => void clear(false)}>
          {busy && <LoaderCircle aria-hidden="true" className="mr-2 h-4 w-4 animate-spin" />}
          Try again
        </Button>
        <Button variant="ghost" className="min-tap-44" disabled={busy} onClick={() => setAsking(true)}>
          Forget
        </Button>
      </div>
      {asking && (
        <Dialog open onOpenChange={(open) => !open && setAsking(false)}>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>Forget what is left?</DialogTitle>
              <DialogDescription>Helmyard stops listing it. What you have not taken away by hand stays in Tailscale.</DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button variant="outline" className="min-tap-44" onClick={() => setAsking(false)}>
                Cancel
              </Button>
              <Button variant="destructive" className="min-tap-44" onClick={() => void clear(true)}>
                Forget
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
    </div>
  )
}
