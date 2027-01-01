import { useState, type FormEvent } from 'react'
import { LoaderCircle } from 'lucide-react'
import { getTailscale } from '@/api/client'
import type { RemoteStatus } from '@/api/remote'
import { Button } from '@/components/ui/button'
import type { ToastFn } from '@/routes/shellContext'
import { NextStep } from './NextStep'
import { Notices, Replaces } from './Notices'
import { isFree, PortChoice } from './PortChoice'
import { Refusal } from './Refusal'
import { useAsked } from './useAsked'

interface Props {
  status: RemoteStatus
  alsoAllowed: boolean
  busy: boolean
  toast: ToastFn
  onSetUp: (port: number, origin: string) => void
  /** There only while an address is being changed. */
  onCancel?: () => void
}

/** The steps of the way through Tailscale: what is missing, or the port and the setup. */
export function TailscaleSetup({ status, alsoAllowed, busy, toast, onSetUp, onCancel }: Props) {
  const { data, failure, asking, look } = useAsked(getTailscale, busy)
  const [picked, setPicked] = useState(0)
  const ready = data?.state === 'ready' ? data : undefined
  const free = ready?.ports.filter(isFree) ?? []
  const port = free.find((one) => one.port === picked) ?? free[0]
  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (port && !busy && !asking) onSetUp(port.port, port.origin)
  }
  return (
    <form onSubmit={submit} className="space-y-3" aria-busy={asking}>
      {onCancel && <Replaces status={status} alsoAllowed={alsoAllowed} />}
      <p>Tailscale makes a private network of your own devices. SessionBay gets an https address that only they can open.</p>
      {!data && !failure && <p className="animate-pulse text-muted-foreground">Asking Tailscale…</p>}
      {failure && <Refusal says={failure.says} reason={failure.reason} command={failure.command} way="tailscale" toast={toast} />}
      {data && !ready && <NextStep step={data} toast={toast} />}
      {ready && (
        <>
          <PortChoice ports={ready.ports} chosen={port?.port} busy={busy} onChange={setPicked} />
          {!port && <p role="status">Both ports are taken. Free one of them in Tailscale, then look again.</p>}
          <Notices status={status}>
            <p>The name of this machine then stands in public lists of certificates.</p>
            {ready.ports.some((one) => !isFree(one)) && <p>Your login cookie goes to every service at this machine’s name, on any port. Set up only if you trust what else it serves.</p>}
            {port && <p>SessionBay changes only this one entry of Tailscale. It can take about a minute, while the certificate is made.</p>}
          </Notices>
        </>
      )}
      <div className="flex flex-wrap gap-2">
        {port && (
          <Button type="submit" className="min-tap-44" disabled={busy || asking}>
            {busy && <LoaderCircle aria-hidden="true" className="mr-2 h-4 w-4 animate-spin" />}
            Set up
          </Button>
        )}
        {/* Not disabled while it asks: that would drop the focus. */}
        <Button type="button" variant="outline" className="min-tap-44" disabled={busy} aria-disabled={asking || undefined} onClick={() => !asking && void look()}>
          {asking && data && <LoaderCircle aria-hidden="true" className="mr-2 h-4 w-4 animate-spin" />}
          Look again
        </Button>
        {onCancel && (
          <Button type="button" variant="ghost" className="min-tap-44" disabled={busy} onClick={onCancel}>
            Cancel
          </Button>
        )}
      </div>
    </form>
  )
}
