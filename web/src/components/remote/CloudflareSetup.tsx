import { useState, type FormEvent } from 'react'
import { LoaderCircle } from 'lucide-react'
import { getCloudflare } from '@/api/client'
import type { AccessRule, CloudflareStatus, RemoteStatus } from '@/api/remote'
import { Button } from '@/components/ui/button'
import type { ToastFn } from '@/routes/shellContext'
import { CloudflareFields, type Values } from './CloudflareFields'
import { NextStep } from './NextStep'
import { Notices, Replaces } from './Notices'
import { Refusal } from './Refusal'
import { useAsked } from './useAsked'

interface Props {
  status: RemoteStatus
  alsoAllowed: boolean
  busy: boolean
  toast: ToastFn
  onSetUp: (origin: string, rule: AccessRule) => void
  /** There only while an address is being changed. */
  onCancel?: () => void
}

/** What was typed, over what the tunnel that is set up has. */
function valuesOf(typed: Partial<Values>, data?: CloudflareStatus): Values {
  return { origin: data?.origin ?? '', team: '', audience: '', email: '', ...data?.rule, ...typed }
}

const trimmed = ({ origin, team, audience, email }: Values): Values => ({ origin: origin.trim(), team: team.trim(), audience: audience.trim(), email: email.trim() })

/** The steps of the way through Cloudflare: what is missing, or the form. */
export function CloudflareSetup({ status, alsoAllowed, busy, toast, onSetUp, onCancel }: Props) {
  const { data, failure, asking, look } = useAsked(getCloudflare, busy)
  // Kept here, so that it stays while the form is away because something is missing again.
  const [typed, setTyped] = useState<Partial<Values>>({})
  const ready = data?.state === 'ready'
  const named = status.way === 'cloudflare'
  const values = valuesOf(typed, data)
  const given = trimmed(values)
  const complete = Object.values(given).every(Boolean)
  const submit = (event: FormEvent) => {
    event.preventDefault()
    const { origin, ...rule } = given
    if (ready && complete && !busy && !asking) onSetUp(origin, rule)
  }
  return (
    // The daemon says what is wrong with a value, in better words than the browser.
    <form noValidate onSubmit={submit} className="space-y-3" aria-busy={asking}>
      {onCancel && (named ? <p>The address stays. Only who comes through changes, once SessionBay has restarted.</p> : <Replaces status={status} alsoAllowed={alsoAllowed} />)}
      <p>A tunnel leads a name of your domain to this computer, and Cloudflare Access lets only you through. Cloudflare can read and change everything that passes.</p>
      {!data && !failure && <p className="animate-pulse text-muted-foreground">Asking this computer…</p>}
      {failure && <Refusal says={failure.says} reason={failure.reason} command={failure.command} way="cloudflare" toast={toast} />}
      {data && !ready && <NextStep step={data} toast={toast} />}
      {ready && (
        <>
          <CloudflareFields values={values} named={named} busy={busy} toast={toast} onChange={(name, value) => setTyped((old) => ({ ...old, [name]: value }))} />
          <Notices status={status}>
            {!named && <p>Setting up can take about a minute.</p>}
          </Notices>
        </>
      )}
      <div className="flex flex-wrap gap-2">
        {ready && (
          <Button type="submit" className="min-tap-44 h-auto whitespace-normal" disabled={busy || asking || !complete}>
            {busy && <LoaderCircle aria-hidden="true" className="mr-2 h-4 w-4 animate-spin" />}
            {named ? 'Change who comes through' : 'Set up'}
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
