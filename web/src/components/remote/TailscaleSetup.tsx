import { useState, type FormEvent } from 'react'
import { LoaderCircle } from 'lucide-react'
import type { RemoteStatus, TailscaleStatus } from '@/api/remote'
import { Button } from '@/components/ui/button'
import type { ToastFn } from '@/routes/shellContext'
import { CopyCommand } from './CopyCommand'
import { Notices, Replaces } from './Notices'
import { isFree, PortChoice } from './PortChoice'
import { Refusal } from './Refusal'
import { useTailscale } from './useTailscale'

interface Props {
  status: RemoteStatus
  alsoAllowed: boolean
  busy: boolean
  toast: ToastFn
  onSetUp: (port: number, origin: string) => void
  /** There only while an address is being changed. */
  onCancel?: () => void
}

/** The one thing that only the user can do next. */
function Missing({ data, toast }: { data: TailscaleStatus; toast: ToastFn }) {
  return (
    <div role="status" className="space-y-2">
      <p>{data.do}.</p>
      {data.command && <CopyCommand command={data.command} toast={toast} />}
      {data.link && (
        <a href={data.link} target="_blank" rel="noreferrer" className="min-tap-44 inline-flex items-center break-all underline underline-offset-2">
          {data.link}
        </a>
      )}
    </div>
  )
}

/** The steps of the way through Tailscale: what is missing, or the port and the setup. */
export function TailscaleSetup({ status, alsoAllowed, busy, toast, onSetUp, onCancel }: Props) {
  const { data, failure, asking, look } = useTailscale(busy)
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
      <p>Tailscale makes a private network of your own devices. Helmyard gets an https address that only they can open.</p>
      {!data && !failure && <p className="animate-pulse text-muted-foreground">Asking Tailscale…</p>}
      {failure && <Refusal says={failure.says} reason={failure.reason} command={failure.command} way="tailscale" toast={toast} />}
      {data && !ready && <Missing data={data} toast={toast} />}
      {ready && (
        <>
          <PortChoice ports={ready.ports} chosen={port?.port} busy={busy} onChange={setPicked} />
          {!port && <p role="status">Both ports are taken. Free one of them in Tailscale, then look again.</p>}
          <Notices status={status}>
            <p>The name of this machine then stands in public lists of certificates.</p>
            {ready.ports.some((one) => !isFree(one)) && <p>Your login cookie goes to every service at this machine’s name, on any port. Set up only if you trust what else it serves.</p>}
            {port && <p>Helmyard changes only this one entry of Tailscale. It can take about a minute, while the certificate is made.</p>}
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
