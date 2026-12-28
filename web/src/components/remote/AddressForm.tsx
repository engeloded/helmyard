import { useState, type FormEvent } from 'react'
import { LoaderCircle } from 'lucide-react'
import type { RemoteStatus } from '@/api/remote'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

interface Props {
  status: RemoteStatus
  /** The address also stands in allowed_origins, so a change takes it from no device. */
  alsoAllowed: boolean
  busy: boolean
  onSave: (origin: string) => void
  /** There only while an address is being changed. */
  onCancel?: () => void
}

/** One's own https address, from a proxy or a tunnel that the user runs. */
export function AddressForm({ status, alsoAllowed, busy, onSave, onCancel }: Props) {
  const [origin, setOrigin] = useState(status.origin)
  const servers = status.connected_servers
  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (origin.trim()) onSave(origin.trim())
  }
  return (
    // The daemon says what is wrong with an address, in better words than the browser.
    <form noValidate onSubmit={submit} className="space-y-3">
      {onCancel ? (
        <p className="[overflow-wrap:anywhere]">
          This replaces {status.origin}.{!alsoAllowed && ' Devices that use it lose their connection.'}
        </p>
      ) : (
        <p>With an https address of your own, your phone or another computer can open Helmyard. A proxy or a tunnel that you run has to lead it here.</p>
      )}
      <div className="space-y-2">
        <Label htmlFor="remote-origin">Your https address</Label>
        <Input
          id="remote-origin"
          // Change, which was pressed, is gone: the focus goes to what it opened.
          autoFocus={Boolean(onCancel)}
          type="url"
          inputMode="url"
          autoCapitalize="none"
          autoCorrect="off"
          autoComplete="off"
          spellCheck={false}
          placeholder="https://helmyard.example.com"
          aria-describedby="remote-origin-about"
          value={origin}
          readOnly={busy}
          onChange={(event) => setOrigin(event.target.value)}
          className="min-tap-44 font-mono"
        />
      </div>
      <div id="remote-origin-about" className="space-y-1 text-xs text-muted-foreground">
        <p>Whoever logs in at the address can run programs on this computer as you. On a computer of an employer, you need its permission.</p>
        {servers > 0 && <p>A login here also reaches your {servers === 1 ? 'connected server' : `${servers} connected servers`}.</p>}
        {!status.restart.available && status.restart.how && <p className="[overflow-wrap:anywhere]">Helmyard cannot restart itself here. After saving: {status.restart.how}.</p>}
      </div>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" className="min-tap-44" disabled={busy || !origin.trim()}>
          {busy && <LoaderCircle aria-hidden="true" className="mr-2 h-4 w-4 animate-spin" />}
          Check and save
        </Button>
        {onCancel && (
          <Button type="button" variant="outline" className="min-tap-44" disabled={busy} onClick={onCancel}>
            Cancel
          </Button>
        )}
      </div>
    </form>
  )
}
