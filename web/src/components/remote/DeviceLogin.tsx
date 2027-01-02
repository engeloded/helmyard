import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import type { RemoteStatus } from '@/api/remote'
import { isClosed } from '@/lib/remote'
import type { ToastFn } from '@/routes/shellContext'
import { LoginCodeMaker } from './LoginCodeMaker'
import { Pane, Panel } from './Panel'

/** Lets one more device in, at an https address that it can open. */
export function DeviceLogin({ status, toast }: { status: RemoteStatus; toast: ToastFn }) {
  const { origins } = status
  const [chosen, setChosen] = useState('')
  const origin = [chosen, status.origin].find((one) => origins.includes(one)) ?? origins[0]
  return (
    <Panel title="Log in a device">
      <Pane>
        {!origin ? (
          <p className="text-muted-foreground">
            {status.way !== '' && !status.in_force ? (
              'A QR code is there once SessionBay has restarted with the address.'
            ) : isClosed(status) ? (
              'There is no QR code while the address is closed.'
            ) : (
              <>
                A QR code needs an https address. Set one up above, or add one under{' '}
                <Link to="/settings/$section" params={{ section: 'network' }} className="text-foreground underline underline-offset-2">
                  Network
                </Link>
                .
              </>
            )}{' '}
            On this computer, <code className="font-mono text-foreground">sessionbay login</code> makes a code.
          </p>
        ) : (
          <>
            {origins.length > 1 ? (
              <fieldset>
                <legend className="font-medium">The device opens SessionBay at</legend>
                {origins.map((one) => (
                  <label key={one} className="min-tap-44 flex min-h-9 items-center gap-2 break-all">
                    <input type="radio" name="login-origin" className="h-4 w-4 shrink-0 accent-primary" checked={one === origin} onChange={() => setChosen(one)} />
                    {one}
                  </label>
                ))}
              </fieldset>
            ) : (
              <p className="text-muted-foreground [overflow-wrap:anywhere]">A phone or another computer can log in at {origin}.</p>
            )}
            {/* A code is of one address, and a restart forgets all of them: then it is gone. */}
            <LoginCodeMaker key={`${origin} ${status.started_at}`} origin={origin} toast={toast} />
          </>
        )}
      </Pane>
    </Panel>
  )
}
