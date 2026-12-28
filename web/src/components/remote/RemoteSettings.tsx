import { getRemote } from '@/api/client'
import { usePolled } from '@/hooks/usePolled'
import type { ToastFn } from '@/routes/shellContext'
import { AddressPanel } from './AddressPanel'
import { DeviceLogin } from './DeviceLogin'
import { Pane, Panel } from './Panel'

const EVERY_MS = 30_000

interface Props {
  /** allowed_origins of the configuration, which stand beside the address set up here. */
  allowed?: string[]
  toast: ToastFn
  onRestarted: () => void
}

/** The address of this Helmyard for other devices, and the login of one more of them. */
export function RemoteSettings({ allowed = [], toast, onRestarted }: Props) {
  const { data, error, reload } = usePolled('remote', '', EVERY_MS, getRemote)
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
  return (
    <>
      <AddressPanel
        status={data}
        allowed={allowed}
        toast={toast}
        reload={reload}
        onRestarted={() => {
          reload()
          onRestarted()
        }}
      />
      <DeviceLogin status={data} toast={toast} />
    </>
  )
}
