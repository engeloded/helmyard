import { useState } from 'react'
import { killSession } from '@/api/client'
import { DialogError } from '@/components/DialogError'
import { ServerName } from '@/components/simple/ServerName'
import { StateDot } from '@/components/StateDot'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { ListedSession, ListServer } from '@/hooks/useSessionSource'
import { useLeaveEnded } from '@/hooks/useToList'
import { errorMessage } from '@/lib/errorMessage'
import { formatElapsed } from '@/lib/relativeTime'
import { isShell } from '@/lib/sessionKind'
import { sessionLabel } from '@/lib/sessionName'
import { rosterView } from '@/lib/sessionOrder'
import { LOOKS, type SessionView } from '@/lib/sessionState'
import type { ToastFn } from '@/routes/shellContext'

/** Which sessions are asked about: those of a group, or the idle ones of the list. */
export interface EndAsk {
  from: 'group' | 'idle'
  /** The group. */
  title?: string
  refs: string[]
}

/** In a group these are ticked from the start: their agent is done. */
const DONE: ReadonlySet<SessionView> = new Set(['idle', 'finished', 'ended'])
const BUSY: ReadonlySet<SessionView> = new Set(['running', 'starting', 'needs_you'])

const count = (n: number) => `${n} ${n === 1 ? 'session' : 'sessions'}`

interface Props extends EndAsk {
  /** All sessions as they are now. */
  sessions: ListedSession[]
  /** The server of a session, where there are several. */
  serverOf: (key: string) => ListServer | undefined
  onClose: () => void
  onToast: ToastFn
}

/** Ends several sessions at once: only those that are ticked when the button is pressed. */
export function EndSessionsDialog({ from, title, refs, sessions, serverOf, onClose, onToast }: Props) {
  const byRef = new Map(sessions.map((item) => [item.ref, item]))
  const [byDefault] = useState<ReadonlySet<string>>(() => new Set(from === 'group' ? refs.filter((ref) => byRef.has(ref) && DONE.has(rosterView(byRef.get(ref)!))) : []))
  /** What the user ticked or unticked, which stands. */
  const [chosen, setChosen] = useState<ReadonlyMap<string, boolean>>(new Map())
  /** Ticked from the start, and seen at work since. */
  const [woke, setWoke] = useState<ReadonlySet<string>>(new Set())
  const [ended, setEnded] = useState<ReadonlySet<string>>(new Set())
  const [failed, setFailed] = useState<ReadonlyMap<string, string>>(new Map())
  const [pending, setPending] = useState(false)
  const leave = useLeaveEnded()

  const listed = refs.flatMap((ref) => (ended.has(ref) ? [] : (byRef.get(ref) ?? [])))
  const newlyBusy = listed.filter((item) => byDefault.has(item.ref) && !chosen.has(item.ref) && !woke.has(item.ref) && BUSY.has(rosterView(item)))
  // Kept, so that one that is done again does not tick itself behind the user's back.
  if (newlyBusy.length > 0) setWoke(new Set([...woke, ...newlyBusy.map(({ ref }) => ref)]))
  const isTicked = ({ ref }: ListedSession) => chosen.get(ref) ?? (byDefault.has(ref) && !woke.has(ref) && !newlyBusy.some((item) => item.ref === ref))
  const ticked = listed.filter(isTicked)
  const unticked = listed.filter((item) => woke.has(item.ref) && !chosen.has(item.ref)).length
  const all = listed.length > 0 && ticked.length === listed.length

  const close = () => {
    onClose()
    ended.forEach(leave)
  }

  const end = async () => {
    const targets = ticked
    setPending(true)
    setFailed(new Map())
    const results = await Promise.allSettled(targets.map(({ ref }) => killSession(ref)))
    const done = targets.filter((_, i) => results[i].status === 'fulfilled').map(({ ref }) => ref)
    const reasons = new Map(results.flatMap((result, i) => (result.status === 'rejected' ? [[targets[i].ref, errorMessage(result.reason)] as const] : [])))
    const stopping = results.filter((result) => result.status === 'fulfilled' && result.value.outcome === 'accepted-pending').length
    if (done.length > 0) {
      onToast({
        title: `${count(done.length)} ended`,
        ...(stopping > 0 && { description: `${count(stopping)} still stopping`, variant: 'warning' as const }),
      })
    }
    setPending(false)
    if (reasons.size === 0) {
      onClose()
      ;[...ended, ...done].forEach(leave)
      return
    }
    setEnded(new Set([...ended, ...done]))
    setFailed(reasons)
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open && !pending) close() }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>End sessions</DialogTitle>
          <DialogDescription>
            Tick the {from === 'idle' ? 'idle sessions' : 'sessions'} to end{title && <> in <span className="text-foreground">{title}</span></>}. Conversations are kept and can be resumed.
            {listed.some(({ session }) => isShell(session)) && ' A shell comes back as a new shell.'}
          </DialogDescription>
        </DialogHeader>
        {listed.length === 0 ? (
          <p className="text-sm text-muted-foreground">None of these sessions is left to end.</p>
        ) : (
          <>
            <label className="min-tap-44 flex items-center gap-2.5 border-b border-border px-1 pb-2 text-sm">
              <Checkbox
                checked={all}
                disabled={pending}
                onCheckedChange={() => setChosen(new Map(listed.map(({ ref }) => [ref, !all])))}
              />
              Select all
            </label>
            <ul className="max-h-[40vh] space-y-0.5 overflow-y-auto">
              {listed.map((item) => {
                const view = rosterView(item)
                const since = view === 'away' ? undefined : (item.wait?.since ?? item.session.last_activity)
                const server = serverOf(item.server)
                return (
                  <li key={item.ref}>
                    <label className="min-tap-44 flex items-center gap-2.5 rounded-lg px-1 py-1 hover:bg-foreground/5">
                      <Checkbox checked={isTicked(item)} disabled={pending} onCheckedChange={(checked) => setChosen(new Map([...chosen, [item.ref, checked === true]]))} />
                      <StateDot tone={LOOKS[view].tone} label="" />
                      <span className="min-w-0 flex-1 truncate text-sm" title={sessionLabel(item.session)}>{sessionLabel(item.session)}</span>
                      {server && <ServerName server={server} className="max-w-[5.25rem] shrink-0 text-xs" />}
                      <span className="shrink-0 text-xs tabular-nums text-muted-foreground">
                        {LOOKS[view].label}{since && ` · ${formatElapsed(since)}`}
                      </span>
                    </label>
                    {failed.has(item.ref) && <p className="break-words pb-1 pl-7 text-xs text-destructive-text">{failed.get(item.ref)}</p>}
                  </li>
                )
              })}
            </ul>
          </>
        )}
        {unticked > 0 && (
          <p role="status" className="text-xs text-warning-foreground">{count(unticked)} started working, and {unticked === 1 ? 'is' : 'are'} no longer ticked.</p>
        )}
        <DialogError title="Not all could be ended" error={failed.size > 0 ? `${count(failed.size)} failed, with the reason above` : null} />
        <DialogFooter>
          <Button variant="outline" className="min-tap-44" onClick={close} disabled={pending}>{ended.size > 0 ? 'Close' : 'Cancel'}</Button>
          <Button variant="destructive" className="min-tap-44" onClick={() => { void end() }} disabled={pending || ticked.length === 0}>
            {pending ? 'Ending…' : `End ${count(ticked.length)}`}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
