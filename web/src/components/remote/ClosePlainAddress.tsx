import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { LoaderCircle, Lock } from 'lucide-react'
import type { RemoteStatus } from '@/api/remote'
import { Button } from '@/components/ui/button'
import { readListen, THIS_MACHINE } from '@/lib/listen'
import { sentence } from '@/lib/remote'
import type { ToastFn } from '@/routes/shellContext'
import { useClosePlainAddress, type CloseStep } from './useClosePlainAddress'

interface Props {
  status: RemoteStatus
  toast: ToastFn
  onClosed?: () => void
  /** The configuration was written. */
  onChanged?: () => void
  /** There where the user can put the offer aside. */
  onDismiss?: () => void
  /** The page has changes that are not saved, which the restart and the written file would cross. */
  unsaved?: boolean
}

const eitherOr = (all: string[], last: string) => (all.length > 1 ? `${all.slice(0, -1).join(', ')} ${last} ${all.at(-1)}` : all.join(''))

/** Offers to stop answering over plain http on the network, once the page is here over https. */
export function ClosePlainAddress({ status, toast, onClosed, onChanged, onDismiss, unsaved }: Props) {
  // Kept from the click: the status stops naming it during the restart, and the card says how it went.
  const [clicked, setClicked] = useState<{ address: string; startedAt: string }>()
  const { step, close, reset } = useClosePlainAddress({
    onChanged,
    onClosed: () => {
      toast({ title: 'The plain address is closed' })
      onClosed?.()
    },
  })
  const address = status.open_listen || clicked?.address
  const busy = step.phase === 'working' || step.phase === 'restarting'
  // What the card said is old once another daemon answers. While it works or restarts, that is its own doing.
  const [seen, setSeen] = useState(status.started_at)
  const isBack = step.phase === 'late' && status.started_at !== clicked?.startedAt
  if (!busy && (seen !== status.started_at || isBack)) {
    setSeen(status.started_at)
    setClicked(undefined)
    reset()
  }
  if (step.phase === 'done' || !address || (!status.open_listen && step.phase === 'idle' && !step.error)) return null
  const offers = step.phase === 'idle' || step.phase === 'working' || step.phase === 'saved' || step.phase === 'unavailable'
  const origins = status.origins.length > 0 ? status.origins : [status.origin]
  const others = origins.filter((origin) => origin !== status.origin.toLowerCase())
  return (
    <section aria-label="Plain address" className="space-y-2 rounded-2xl border border-primary/25 bg-card/80 px-4 py-3 text-sm [overflow-wrap:anywhere]">
      <h2 className="flex items-center gap-2 font-medium">
        <Lock aria-hidden="true" className="h-4 w-4 shrink-0 text-primary" />
        Close the plain address?
      </h2>
      <p className="text-muted-foreground">
        Others on the network can still open SessionBay over plain http at port {readListen(address).port}. Close that? Then only{' '}
        <span className="text-foreground">{origins.join(', ')}</span> and the computer that runs SessionBay lead here. Sessions keep running.
      </p>
      {others.length > 0 && <p className="text-muted-foreground">If the proxy of {eitherOr(others, 'or')} runs on another computer, that address stops working.</p>}
      <State step={step} listen={`${THIS_MACHINE}:${readListen(address).port}`} />
      <div className="flex flex-wrap items-center gap-2">
        {offers && unsaved && <p>Save or discard your unsaved changes first.</p>}
        {offers && !unsaved && (
          <Button
            size="sm"
            className="min-tap-44"
            disabled={busy}
            onClick={() => {
              setClicked({ address, startedAt: status.started_at })
              void close(address)
            }}
          >
            {step.phase === 'saved' ? 'Try the restart again' : 'Close the plain address'}
          </Button>
        )}
        {onDismiss && !busy && (
          <Button variant="ghost" size="sm" className="min-tap-44 text-muted-foreground" onClick={onDismiss}>
            Not now
          </Button>
        )}
      </div>
    </section>
  )
}

const failed = 'rounded-md border border-destructive/50 bg-destructive/10 px-3 py-2 text-destructive-text'

function State({ step, listen }: { step: CloseStep; listen: string }) {
  const code = (text: string) => <code className="font-mono text-foreground">{text}</code>
  switch (step.phase) {
    case 'idle':
      return step.error ? (
        <p role="alert" className={failed}>
          {step.error}
        </p>
      ) : null
    case 'saved':
      return (
        <p role="alert" className={failed}>
          Saved, but not in force yet. {sentence(step.error)}
        </p>
      )
    case 'unavailable':
      return (
        <p role="alert" className={failed}>
          The plain address cannot be closed right now, so nothing was changed.{step.warning && ` ${sentence(step.warning)}`}
        </p>
      )
    case 'by-hand':
      return (
        <p role="status">
          The file cannot be changed from here: {step.why.replace(/\.+$/, '')}. This click changed nothing. To close it by hand, put {code(`listen: ${listen}`)} in {code(step.path)} on that computer, and restart SessionBay.
        </p>
      )
    case 'other-changes':
      return (
        <p role="status">
          The configuration file has other changes that are not in force, and a restart would put them in force too. This click changed nothing. Look at them in{' '}
          <Link to="/settings/$section" params={{ section: 'network' }} className="text-foreground underline underline-offset-2">
            Settings
          </Link>{' '}
          first.
        </p>
      )
    case 'restart-by-hand':
      return <p role="status">Saved, but not in force yet. {sentence(step.how)}</p>
    case 'working':
      return (
        <p role="status" className="flex items-center gap-2 text-muted-foreground">
          <LoaderCircle aria-hidden="true" className="h-4 w-4 shrink-0 animate-spin" />
          Closing…
        </p>
      )
    case 'restarting':
      return (
        // data-restarting keeps the shell from saying that the daemon is down.
        <p role="status" data-restarting className="flex items-center gap-2 font-medium">
          <LoaderCircle aria-hidden="true" className="h-4 w-4 shrink-0 animate-spin" />
          SessionBay restarts. This page goes on by itself. The sessions keep running.
        </p>
      )
    case 'late':
      return (
        <p role="alert" data-restarting className="font-medium">
          SessionBay has not come back. Look at it on the machine itself with {code('sessionbay doctor')}.
        </p>
      )
    case 'done':
      return null
  }
}
