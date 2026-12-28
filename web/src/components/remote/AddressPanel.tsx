import { useRef, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { lookAtRemote } from '@/api/client'
import type { RemoteStatus } from '@/api/remote'
import { Button } from '@/components/ui/button'
import { isHttps, sentence } from '@/lib/remote'
import type { ToastFn } from '@/routes/shellContext'
import { AddressNow } from './AddressNow'
import { AddressWarning } from './AddressWarning'
import { ChangeQuestion } from './ChangeQuestion'
import { ChangeState } from './ChangeState'
import { Removed } from './Cleanup'
import { Leftovers } from './Leftovers'
import { Pane, Panel } from './Panel'
import { RemoveDialog } from './RemoveDialog'
import { SetAddress } from './SetAddress'
import { useRemoteChange } from './useRemoteChange'

interface Props {
  status: RemoteStatus
  allowed: string[]
  toast: ToastFn
  reload: () => void
  onRestarted: () => void
}

/** The other https addresses of the configuration, which need nothing from here. */
function UnderNetwork({ origins }: { origins: string[] }) {
  if (origins.length === 0) return null
  const one = origins.length === 1
  return (
    <p className="px-1.5 pt-2 text-xs text-muted-foreground [overflow-wrap:anywhere]">
      {origins.join(', ')} {one ? 'stands' : 'stand'} under{' '}
      <Link to="/settings/$section" params={{ section: 'network' }} className="text-foreground underline underline-offset-2">
        Network
      </Link>
      , and {one ? 'works' : 'work'} for QR codes as well.
    </p>
  )
}

/** The one address that is set up from here: none yet, or what it is and how to change or remove it. */
export function AddressPanel({ status, allowed, toast, reload, onRestarted }: Props) {
  const [wantsEdit, setEditing] = useState(false)
  // The address can be removed elsewhere while its form is open.
  const editing = wantsEdit && status.way !== ''
  const [removing, setRemoving] = useState(false)
  // Cancel goes with the form, so the focus goes back to the button that opened it.
  const [cancelled, setCancelled] = useState(false)
  const heading = useRef<HTMLHeadingElement>(null)
  // The address of a tunnel that was removed: some of it only the user can delete.
  const [removed, setRemoved] = useState('')
  const change = useRemoteChange(status, {
    onChanged: () => {
      setEditing(false)
      reload()
    },
    onRestarted: (to, saved) => {
      setEditing(false)
      const done = to ? 'The new address is in force' : 'The address was removed'
      toast({ title: saved ? done : 'Helmyard restarted. Look whether the address is the one you want' })
      onRestarted()
    },
    onRefused: reload,
  })
  const { step } = change
  const busy = step.phase === 'sending' || step.phase === 'asking'
  const waits = step.phase === 'restarting' || step.phase === 'late' || step.phase === 'moved'
  const askToRemove = () => {
    setRemoving(true)
    // The last look can be older than another name or account, which decides what a removal can take away.
    if (status.way === 'tailscale') void lookAtRemote().then(reload, () => {})
  }
  const own = allowed.filter(isHttps)
  const alsoAllowed = own.some((origin) => origin.toLowerCase() === status.origin)
  return (
    <Panel title="Address" headingRef={heading}>
      <Pane>
        <ChangeState status={status} step={step} toast={toast} />
        {removed && status.way === '' && step.phase === 'idle' && (
          <Removed
            origin={removed}
            onDone={() => {
              setRemoved('')
              heading.current?.focus()
            }}
          />
        )}
        {!waits && (
          <>
            {status.problem && (
              <div className="space-y-2">
                <p role="alert" className="break-words text-destructive-text">
                  The address that was set up is not used: {status.problem}.
                </p>
                {status.newer ? (
                  <p>Update Helmyard, or go back to the version that made it.</p>
                ) : (
                  <Button variant="outline" className="min-tap-44" disabled={busy} onClick={() => setRemoving(true)}>
                    Remove
                  </Button>
                )}
              </div>
            )}
            {status.way === '' && !status.in_force && !status.problem && (
              <p className="[overflow-wrap:anywhere]">The former address stays in force until Helmyard restarts.{status.restart.how ? ` ${sentence(status.restart.how)}` : ''}</p>
            )}
            <AddressWarning status={status} toast={toast} reload={reload} />
            {status.way !== '' && !editing && <AddressNow
                status={status}
                busy={busy}
                focusChange={cancelled}
                onChange={() => {
                  setCancelled(false)
                  setEditing(true)
                }}
                onRemove={askToRemove}
              />}
            {!status.problem && status.ways.length > 0 && (status.way === '' || editing) && (
              <SetAddress
                status={status}
                alsoAllowed={alsoAllowed}
                busy={busy}
                toast={toast}
                onChange={change.start}
                onCancel={
                  editing
                    ? () => {
                        setCancelled(true)
                        setEditing(false)
                      }
                    : undefined
                }
              />
            )}
            <Leftovers leftovers={status.leftovers} toast={toast} reload={reload} after={heading} />
          </>
        )}
      </Pane>
      <UnderNetwork origins={own.map((origin) => origin.toLowerCase())} />
      {step.phase === 'asking' && <ChangeQuestion reason={step.reason} way={step.next.change?.way} says={step.says} onYes={change.yes} onNo={change.no} />}
      {removing && (
        <RemoveDialog
          origin={status.origin}
          way={status.way}
          alsoAllowed={alsoAllowed}
          after={heading}
          outOfReach={status.out_of_reach}
          onRemove={() => {
            setRemoving(false)
            setRemoved(status.way === 'cloudflare' ? status.origin : '')
            change.start(null)
          }}
          onClose={() => setRemoving(false)}
        />
      )}
    </Panel>
  )
}
