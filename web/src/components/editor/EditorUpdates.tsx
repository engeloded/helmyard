import { useState } from 'react'
import type { EditorOffer, EditorUpdateStatus } from '@/api/editor'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { formatRelative } from '@/lib/relativeTime'

interface Props {
  status: EditorUpdateStatus
  license: string
  busy: boolean
  check: () => Promise<void>
  update: (offer: EditorOffer) => Promise<void>
}

export function EditorUpdates({ status, license, busy, check, update }: Props) {
  const { current, offer, checked_at: checkedAt, checking: daemonChecking, error, job } = status
  const [confirming, setConfirming] = useState('')
  const [accepted, setAccepted] = useState(false)
  const [asking, setAsking] = useState(false)
  const checking = asking || daemonChecking
  const look = async () => {
    setAsking(true)
    try {
      await check()
    } finally {
      setAsking(false)
    }
  }
  const close = () => {
    setConfirming('')
    setAccepted(false)
  }
  return (
    <div className="space-y-2">
      {error && <p role="alert" className="break-words text-destructive-text">{error}</p>}
      {offer ? (
        <p>VS Code {offer.version} is available. You have {current}.</p>
      ) : checkedAt && !error && (
        <p role="status" className="text-muted-foreground">You’re up to date. Checked {formatRelative(checkedAt)}.</p>
      )}
      {offer && confirming === offer.id ? (
        <div className="space-y-2 rounded-xl border border-border p-3" role="group" aria-label={`Confirm VS Code ${offer.version} update`}>
          <p className="font-medium">Update VS Code from {current} to {offer.version}?</p>
          <p>VS Code restarts and ends what runs in its terminals. Your settings, extensions and files stay. SessionBay and your agent sessions keep running.</p>
          <p>
            VS Code Server is Microsoft’s program for your own use. It may send data to Microsoft.{' '}
            <a href={license} target="_blank" rel="noreferrer" className="font-medium underline underline-offset-2">Read Microsoft’s license</a>
          </p>
          <label className="flex min-h-11 cursor-pointer items-center gap-3 font-medium">
            <Checkbox checked={accepted} onCheckedChange={(on) => setAccepted(on === true)} disabled={busy} />
            I accept the license of VS Code Server {offer.version}
          </label>
          <div className="flex flex-wrap gap-2">
            <Button disabled={busy || !accepted} onClick={() => { close(); void update(offer) }}>
              Update to {offer.version}
            </Button>
            <Button variant="ghost" onClick={close}>Cancel</Button>
          </div>
        </div>
      ) : (
        <div className="flex flex-wrap gap-2">
          {offer && (
            <Button disabled={busy || checking} onClick={() => { setAccepted(false); setConfirming(offer.id) }}>
              {job?.error && job.version === offer.version ? 'Retry update to' : 'Update to'} {offer.version}…
            </Button>
          )}
          <Button variant="outline" disabled={busy || checking} onClick={() => void look()}>
            {checking ? 'Checking…' : 'Check for updates'}
          </Button>
        </div>
      )}
    </div>
  )
}
