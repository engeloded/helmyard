import { useEffect, useState } from 'react'
import { getRemote } from '@/api/client'
import type { RemoteWay } from '@/api/remote'
import { usePolled } from '@/hooks/usePolled'
import type { ToastFn } from '@/routes/shellContext'
import { AddressPanel } from './AddressPanel'
import { ClosePlainAddress } from './ClosePlainAddress'
import { DeviceLogin } from './DeviceLogin'
import { Pane, Panel } from './Panel'

const EVERY_MS = 30_000
/** What a change leaves is known at its end, which is seconds away. */
const CHANGING_MS = 2000

interface Props {
  /** allowed_origins of the configuration, which stand beside the address set up here. */
  allowed?: string[]
  toast: ToastFn
  onRestarted: () => void
  /** The way whose steps are open while no address is set up. */
  way?: RemoteWay
  onWayUsed?: () => void
  /** The Settings have changes that are not saved. */
  unsaved?: boolean
  /** Of the daemon that the page last heard of: another one is asked for the address at once. */
  startedAt?: string
}

/** The address of this SessionBay for other devices, and the login of one more of them. */
export function RemoteSettings({ allowed = [], toast, onRestarted, way, onWayUsed, unsaved, startedAt = '' }: Props) {
  const [changing, setChanging] = useState(false)
  const { data, error, reload } = usePolled('remote', startedAt, changing ? CHANGING_MS : EVERY_MS, getRemote)
  useEffect(() => setChanging(data?.changing === true), [data])
  if (!data) {
    return (
      <Panel title="Address">
        <Pane>
          {error ? (
            <p role="alert" className="break-words text-destructive-text">
              The address could not be read: {error}
            </p>
          ) : (
            <p className="animate-pulse text-muted-foreground">Loading the address…</p>
          )}
        </Pane>
      </Panel>
    )
  }
  const restarted = () => {
    reload()
    onRestarted()
  }
  return (
    <>
      <ClosePlainAddress status={data} toast={toast} onClosed={restarted} onChanged={onRestarted} unsaved={unsaved} />
      <AddressPanel
        way={way}
        onWayUsed={onWayUsed}
        status={data}
        allowed={allowed}
        toast={toast}
        reload={reload}
        onRestarted={restarted}
      />
      <DeviceLogin status={data} toast={toast} />
    </>
  )
}
