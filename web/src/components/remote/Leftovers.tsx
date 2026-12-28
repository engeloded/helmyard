import { useState, type RefObject } from 'react'
import { LoaderCircle } from 'lucide-react'
import { clearLeftovers } from '@/api/client'
import type { RemoteLeftover } from '@/api/remote'
import { APIError } from '@/api/types'
import { Button } from '@/components/ui/button'
import { errorMessage } from '@/lib/errorMessage'
import type { ToastFn } from '@/routes/shellContext'
import { ForgetDialog } from './ForgetDialog'
import { LeftoverList } from './LeftoverList'
import { Refusal } from './Refusal'

interface Props {
  leftovers: RemoteLeftover[]
  toast: ToastFn
  reload: () => void
  /** Takes the focus when this goes away with the button that held it. */
  after: RefObject<HTMLHeadingElement | null>
}

/** What an earlier change made and could not take away. */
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
  const tailscale = leftovers.filter((one) => one.way !== 'cloudflare')
  const cloudflare = leftovers.filter((one) => one.way === 'cloudflare')
  const way = tailscale.length === 0 ? 'cloudflare' : 'tailscale'
  const where = [tailscale.length > 0 && 'in Tailscale', cloudflare.length > 0 && 'at Cloudflare'].filter(Boolean).join(' and ')
  return (
    <div role="group" aria-label="Left behind" className="space-y-2 rounded-md border border-input px-3 py-2">
      <p className="font-semibold">Left behind</p>
      <LeftoverList leftovers={tailscale} toast={toast}>
        Helmyard could not take away what it made Tailscale serve for an earlier address.
      </LeftoverList>
      <LeftoverList leftovers={cloudflare} toast={toast}>
        A tunnel that Helmyard made is still at Cloudflare. After a setup that did not finish, try again with the same name: it goes on with this tunnel. Or take it away, and delete the DNS record
        of the name and the Access application at Cloudflare.
      </LeftoverList>
      {failure && <Refusal says={failure.says} reason={failure.reason} command={failure.command} way={way} toast={toast} />}
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" className="min-tap-44" disabled={busy} onClick={() => void clear(false)}>
          {busy && <LoaderCircle aria-hidden="true" className="mr-2 h-4 w-4 animate-spin" />}
          {way === 'cloudflare' ? 'Take it away' : 'Try again'}
        </Button>
        <Button variant="ghost" className="min-tap-44" disabled={busy} onClick={() => setAsking(true)}>
          Forget
        </Button>
      </div>
      {asking && <ForgetDialog where={where} onForget={() => void clear(true)} onClose={() => setAsking(false)} />}
    </div>
  )
}
