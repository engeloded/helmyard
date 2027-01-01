import { useState, type RefObject } from 'react'
import { forgetTunnelNames } from '@/api/client'
import type { RemoteStatus } from '@/api/remote'
import { Button } from '@/components/ui/button'
import { errorMessage } from '@/lib/errorMessage'
import type { ToastFn } from '@/routes/shellContext'
import { Refusal } from './Refusal'

interface Props {
  status: RemoteStatus
  toast: ToastFn
  reload: () => void
  /** Takes the focus when this goes away with its button. */
  after: RefObject<HTMLHeadingElement | null>
}

/** The names that led to a tunnel and that Cloudflare may still have, until the user says that they are deleted. */
export function StillToDelete({ status, toast, reload, after }: Props) {
  const [busy, setBusy] = useState(false)
  const [failure, setFailure] = useState('')
  const names = status.names ?? []
  if (names.length === 0) return null
  const needsCert = status.way === 'cloudflare' || status.leftovers.some((one) => one.way === 'cloudflare')
  const done = async () => {
    setBusy(true)
    setFailure('')
    try {
      await forgetTunnelNames()
      after.current?.focus()
    } catch (error) {
      setFailure(errorMessage(error))
    }
    setBusy(false)
    reload()
  }
  return (
    <div role="group" aria-label="Still to delete" className="space-y-2 rounded-md border border-primary/50 px-3 py-2">
      <p className="font-semibold">Still to delete</p>
      <p>Delete these at Cloudflare yourself, since SessionBay cannot. For each name, the DNS record and the Access application, if there is one:</p>
      <ul className="space-y-1">
        {names.map((name) => (
          <li key={name} className="break-all font-mono text-[13px]">
            {name}
          </li>
        ))}
      </ul>
      {!needsCert && (
        <p className="[overflow-wrap:anywhere]">
          The file <code className="font-mono text-[13px]">~/.cloudflared/cert.pem</code> stays on this computer. Whoever has it can change tunnels and DNS names of your domain: delete it if nothing else uses it.
        </p>
      )}
      {failure && <Refusal says={failure} toast={toast} />}
      <Button variant="outline" className="min-tap-44" disabled={busy} onClick={() => void done()}>
        I have deleted them
      </Button>
    </div>
  )
}
