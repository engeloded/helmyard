import { useState, type FormEvent } from 'react'
import { LoaderCircle } from 'lucide-react'
import type { RemoteStatus } from '@/api/remote'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Notices, Replaces } from './Notices'

interface Props {
  status: RemoteStatus
  /** The address also stands in allowed_origins, so a change takes it from no device. */
  alsoAllowed: boolean
  busy: boolean
  /** The field takes the focus as it comes: Change opened it. */
  focus?: boolean
  onSave: (origin: string) => void
  /** There only while an address is being changed. */
  onCancel?: () => void
}

/** One's own https address, from a proxy or a tunnel that the user runs. */
export function AddressForm({ status, alsoAllowed, busy, focus, onSave, onCancel }: Props) {
  // An address that Tailscale made is not one to start an own one from.
  const [origin, setOrigin] = useState(status.way === 'other' ? status.origin : '')
  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (origin.trim()) onSave(origin.trim())
  }
  return (
    // The daemon says what is wrong with an address, in better words than the browser.
    <form noValidate onSubmit={submit} className="space-y-3">
      {onCancel ? (
        <Replaces status={status} alsoAllowed={alsoAllowed} />
      ) : (
        <p>With an https address of your own, your phone or another computer can open SessionBay. A proxy or a tunnel that you run has to lead it here.</p>
      )}
      <div className="space-y-2">
        <Label htmlFor="remote-origin">Your https address</Label>
        <Input
          id="remote-origin"
          // Change, which was pressed, is gone: the focus goes to what it opened.
          autoFocus={focus}
          type="url"
          inputMode="url"
          autoCapitalize="none"
          autoCorrect="off"
          autoComplete="off"
          spellCheck={false}
          placeholder="https://sessionbay.example.com"
          aria-describedby="remote-origin-about"
          value={origin}
          readOnly={busy}
          onChange={(event) => setOrigin(event.target.value)}
          className="min-tap-44 font-mono"
        />
      </div>
      <Notices status={status} id="remote-origin-about" />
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
