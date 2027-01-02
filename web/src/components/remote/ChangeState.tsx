import { LoaderCircle } from 'lucide-react'
import type { RemoteStatus } from '@/api/remote'
import { Button } from '@/components/ui/button'
import type { ToastFn } from '@/routes/shellContext'
import { Cleanup } from './Cleanup'
import { Refusal } from './Refusal'
import type { Change, Step } from './useRemoteChange'

const link = 'break-all text-foreground underline underline-offset-2'

function Reload() {
  return (
    <Button variant="outline" className="min-tap-44" onClick={() => window.location.reload()}>
      Load the page again
    </Button>
  )
}

/** Where to go on when the address of this page is gone, or may be. */
function Moved({ status, change, saved }: { status: RemoteStatus; change: Change; saved: boolean }) {
  if (saved && change?.way === 'cloudflare' && isHere(change.origin)) return <NewRule />
  const next = change?.origin.replace(/\/+$/, '')
  const others = next ? [next] : status.origins.filter((origin) => origin !== window.location.origin)
  return (
    // data-restarting keeps the shell from saying that the daemon is down: it is, at this address only.
    <div role="status" data-restarting className="space-y-2">
      <p className="font-semibold">
        {saved ? 'Saved. SessionBay restarts, and this page’s address is no longer served.' : 'No answer came, so it is not known whether the address was changed.'}
      </p>
      {others.length > 0 ? (
        <>
          <p>{saved ? 'Go on at:' : 'If it was, go on at:'}</p>
          <ul>
            {others.map((origin) => (
              <li key={origin}>
                <a href={`${origin}/settings/remote`} className={`min-tap-44 inline-flex items-center ${link}`}>
                  {origin}
                </a>
              </li>
            ))}
          </ul>
          <p className="text-muted-foreground">
            To log in there, run <code className="font-mono">sessionbay login</code> on the machine that runs SessionBay.
          </p>
        </>
      ) : (
        <p>
          {saved ? 'Go on' : 'If it was, go on'} on the machine that runs SessionBay: run <code className="font-mono">sessionbay login</code> there and open the link it prints.
        </p>
      )}
      {!change && status.way === 'cloudflare' && <Cleanup origin={status.origin} />}
      {!saved && <Reload />}
    </div>
  )
}

const isHere = (origin: string) => origin.replace(/\/+$/, '').toLowerCase() === `https://${window.location.host}`

/** The address stays, and only who comes through changes. */
function NewRule() {
  return (
    <div role="status" data-restarting className="space-y-2">
      <p className="font-semibold">Saved. SessionBay restarts, and this page then has to pass the new rule.</p>
      <p>
        Load it again in a moment. If the new rule does not let you in, run <code className="font-mono">sessionbay login</code> on the machine that runs SessionBay and open the link it prints.
      </p>
      <Reload />
    </div>
  )
}

function sending(change: Change) {
  if (!change) return 'Removing the address…'
  if (change.way === 'tailscale') return 'Setting up Tailscale. It makes a certificate for the address, so this can take about a minute.'
  if (change.way === 'cloudflare') return 'Asking Cloudflare and setting it up, so this can take about a minute.'
  return 'Checking that the address leads here. This takes up to 10 seconds.'
}

/** What a change is doing, or why it did not happen. */
export function ChangeState({ status, step, toast }: { status: RemoteStatus; step: Step; toast: ToastFn }) {
  if (step.phase === 'sending') {
    return (
      <p role="status" ref={(shown) => shown?.scrollIntoView?.({ block: 'nearest' })} className="flex items-center gap-2 text-muted-foreground">
        <LoaderCircle aria-hidden="true" className="h-4 w-4 shrink-0 animate-spin" />
        {sending(step.change)}
      </p>
    )
  }
  if (step.phase === 'restarting') {
    return (
      <p role="status" data-restarting className="flex items-center gap-2 font-medium">
        <LoaderCircle aria-hidden="true" className="h-4 w-4 shrink-0 animate-spin" />
        {step.saved ? 'SessionBay restarts. This page goes on by itself. The sessions keep running.' : 'No answer came. Waiting for SessionBay…'}
      </p>
    )
  }
  if (step.phase === 'late') {
    return (
      <div role="alert" data-restarting className="space-y-2">
        <p className="font-semibold">SessionBay has not come back.</p>
        <p className="text-muted-foreground">
          Look at it on the machine itself with <code className="font-mono text-foreground">sessionbay doctor</code>. The sessions keep running.
        </p>
        <Reload />
      </div>
    )
  }
  if (step.phase === 'moved') return <Moved status={status} change={step.change} saved={step.saved} />
  if (step.phase !== 'idle') return null
  if (step.error) return <Refusal says={step.error} reason={step.reason} command={step.command} way={step.way} toast={toast} />
  if (step.unanswered) return <Refusal says="No answer came, so look whether the address below is the one you want." toast={toast} />
  if (step.how) {
    return (
      <p role="status" className="rounded-md border border-primary/50 px-3 py-2 [overflow-wrap:anywhere]">
        Saved. To put it in force: {step.how}.
      </p>
    )
  }
  return null
}
