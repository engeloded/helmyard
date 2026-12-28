import { useEffect, useState } from 'react'
import type { RemoteStatus, RemoteWay } from '@/api/remote'
import type { ToastFn } from '@/routes/shellContext'
import { Button } from '@/components/ui/button'
import { AddressForm } from './AddressForm'
import { CloudflareSetup } from './CloudflareSetup'
import { TailscaleSetup } from './TailscaleSetup'
import type { Change } from './useRemoteChange'
import { WayChoice } from './WayChoice'

interface Props {
  status: RemoteStatus
  alsoAllowed: boolean
  busy: boolean
  toast: ToastFn
  onChange: (change: NonNullable<Change>) => void
  /** There only while an address is being changed. */
  onCancel?: () => void
  /** Chosen from the start, when it can be set up here and there is no address yet. */
  way?: RemoteWay
  onWayUsed?: () => void
}

/** The choice of the way, and the steps of the chosen one. */
export function SetAddress({ status, alsoAllowed, busy, toast, onChange, onCancel, way: asked, onWayUsed }: Props) {
  const offersChoice = status.ways.length > 1
  const [way, setWay] = useState<RemoteWay | ''>(offersChoice ? status.way || (asked && status.ways.includes(asked) ? asked : '') : 'other')
  // What Change opens takes the focus once, and not again while the user goes through the choice.
  const [opened, setOpened] = useState(Boolean(onCancel))
  // The way that was asked for is chosen now, and is not to be chosen again when this is shown anew.
  useEffect(() => {
    if (asked) onWayUsed?.()
  }, [asked, onWayUsed])
  return (
    <div className="space-y-3">
      {offersChoice && (
        <WayChoice
          ways={status.ways}
          way={way}
          busy={busy}
          focus={opened && way !== 'other'}
          onChange={(next) => {
            setOpened(false)
            setWay(next)
          }}
        />
      )}
      {way === 'tailscale' && <TailscaleSetup status={status} alsoAllowed={alsoAllowed} busy={busy} toast={toast} onSetUp={(port, origin) => onChange({ way: 'tailscale', port, origin })} onCancel={onCancel} />}
      {way === 'cloudflare' && <CloudflareSetup status={status} alsoAllowed={alsoAllowed} busy={busy} toast={toast} onSetUp={(origin, rule) => onChange({ way: 'cloudflare', origin, ...rule })} onCancel={onCancel} />}
      {way === 'other' && <AddressForm status={status} alsoAllowed={alsoAllowed} busy={busy} focus={opened} onSave={(origin) => onChange({ way: 'other', origin })} onCancel={onCancel} />}
      {way === '' && onCancel && (
        <Button variant="ghost" className="min-tap-44" onClick={onCancel}>
          Cancel
        </Button>
      )}
    </div>
  )
}
