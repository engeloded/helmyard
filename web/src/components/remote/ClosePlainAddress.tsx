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
}

/** Offers to stop answering over plain http on the network, once the page is here over https. */
export function ClosePlainAddress({ status, toast, onClosed, onChanged, onDismiss }: Props) {
  // Kept from the click: the status stops naming it during the restart, and the card says how it went.
  const [clicked, setClicked] = useState('')
  const { step, close } = useClosePlainAddress({
    onChanged,
    onClosed: () => {
      toast({ title: 'The plain address is closed' })
      onClosed?.()
    },
  })
  const address = status.open_listen || clicked
  if (step.phase === 'done' || !address || (!status.open_listen && step.phase === 'idle' && !step.error)) return null
  const busy = step.phase === 'working' || step.phase === 'restarting'
  const offers = step.phase === 'idle' || step.phase === 'working' || step.phase === 'saved'
  return (
    <section aria-label="Plain address" className="space-y-2 rounded-2xl border border-primary/25 bg-card/80 px-4 py-3 text-sm [overflow-wrap:anywhere]">
      <h2 className="flex items-center gap-2 font-medium">
        <Lock aria-hidden="true" className="h-4 w-4 shrink-0 text-primary" />
        Close the plain address?
      </h2>
      <p className="text-muted-foreground">
        You are here over https now. Helmyard still answers over plain http on the network too, at <code className="font-mono text-foreground">{address}</code>. Close that? Then only{' '}
        <span className="text-foreground">{status.origin}</span> and the computer that runs Helmyard itself lead here. Browsers and other Helmyards that use the plain address have to use the new one.
        Sessions keep running.
      </p>
      <State step={step} listen={`${THIS_MACHINE}:${readListen(address).port}`} />
      <div className="flex flex-wrap items-center gap-2">
        {offers && (
          <Button
            size="sm"
            className="min-tap-44"
            disabled={busy}
            onClick={() => {
              setClicked(address)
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
          Saved, but not in force yet. {step.error}
        </p>
      )
    case 'by-hand':
      return (
        <p role="status">
          The file cannot be changed from here: {step.why}. Nothing was changed. To close it by hand, put {code(`listen: ${listen}`)} in {code(step.path)} on that computer, and restart Helmyard.
        </p>
      )
    case 'other-changes':
      return (
        <p role="status">
          The configuration file has other changes that are not in force, and a restart would put them in force too. Nothing was changed. Look at them in{' '}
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
          Helmyard restarts. This page goes on by itself. The sessions keep running.
        </p>
      )
    case 'late':
      return (
        <p role="alert" data-restarting className="font-medium">
          Helmyard has not come back. Look at it on the machine itself with {code('helmyard doctor')}.
        </p>
      )
    case 'done':
      return null
  }
}
