import { useEffect, useId, useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { BoardAt, TaskLook, TaskPlan, TaskRef } from '@/api/tasks'
import { useTaskPlan } from '@/hooks/useTaskPlan'
import { useUnsaved } from '@/lib/workspace/edits'
import { isReloading, useTyped } from '@/lib/tasks/origins'
import { ReadAnew } from './ElsewhereNotes'
import { LoseTextDialog } from './TaskQuestions'

const Key = ({ of }: { of: string }) => <span className="whitespace-nowrap font-mono text-xs">{of}</span>

const Keys = ({ of }: { of: string[] }) =>
  of.map((key, i) => (
    <span key={key}>
      {i > 0 && ', '}
      <Key of={key} />
    </span>
  ))

const keysOf = (refs: TaskRef[]) => refs.map(({ key }) => key)

/** What a look told, in words. */
function Steps({ look }: { look: TaskLook }) {
  return (
    <ul className="list-disc space-y-1 pl-4">
      {look.created.map(({ key, title }) => (
        <li key={`new ${key}`}>
          <Key of={key} /> is made: {title}
        </li>
      ))}
      {look.closed.map(({ key, by }) => (
        <li key={`closed ${key}`}>
          <Key of={key} /> closes{by.length > 0 && <> and leads to <Keys of={by} /></>}
        </li>
      ))}
      {look.changed.map(({ key, fields }) => (
        <li key={`changed ${key}`}>
          <Key of={key} /> changes: {fields.join(', ')}
        </li>
      ))}
      {look.holders.length > 0 && (
        <li>
          <Keys of={keysOf(look.holders)} /> {look.holders.length === 1 ? 'holds' : 'hold'} other tickets, or in another order
        </li>
      )}
      {look.notes.map((text) => (
        <li key={text}>{text}</li>
      ))}
    </ul>
  )
}

interface Props {
  board: BoardAt
  title: string
  description: string
  /** What the choices make, null while they are not complete. */
  plan: TaskPlan | null
  /** What the choices still lack. */
  missing?: string
  verb: string
  /** Something was written in it, which a slip beside it would lose. */
  isDirty?: boolean
  /** What was written. */
  typed?: string[]
  children?: ReactNode
  onChanged: () => Promise<unknown>
  onDone: (done: TaskLook) => void
  onClose: () => void
}

/** Shows what the choices in it would do before anything happens. */
export function PlanDialog({ board, title, description, plan, missing, verb, isDirty, typed, children, onChanged, onDone, onClose }: Props) {
  const { look, error, isLooking, pending, isLate, apply, again } = useTaskPlan(board, plan, onChanged)
  const active = look ? keysOf(look.active) : []
  const [isSure, setSure] = useState(false)
  const [isLeaving, setLeaving] = useState(false)
  const agree = useId()
  useUnsaved(Boolean(isDirty), '/tasks?')
  useTyped(() => (isDirty ? [{ project: board.project, label: title, text: (typed ?? []).filter(Boolean).join('\n') }] : []))
  // Back asks by itself, and a reload would not.
  useEffect(() => {
    if (!isDirty) return
    const hold = (event: BeforeUnloadEvent) => void (isReloading() || event.preventDefault())
    window.addEventListener('beforeunload', hold)
    return () => window.removeEventListener('beforeunload', hold)
  }, [isDirty])
  const asked = active.join()
  // An answer is for the tickets that it was asked about.
  useEffect(() => setSure(false), [asked])
  const isReady = Boolean(look?.code) && look!.problems.length === 0 && (active.length === 0 || isSure)
  return (
    <Dialog open onOpenChange={(open) => !open && !pending && (isDirty ? setLeaving(true) : onClose())}>
      <DialogContent className="scroll-pb-28">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        <form
          className="min-w-0 space-y-4"
          onSubmit={async (event) => {
            event.preventDefault()
            if (!isReady || pending) return
            const done = await apply()
            if (done) onDone(done)
          }}
        >
          <fieldset disabled={pending} className="min-w-0 space-y-4">
            {children}
          </fieldset>
          <section aria-label="What will happen" aria-live="polite" className="min-w-0 space-y-2 break-words rounded-xl border border-border bg-background/60 p-3 text-sm">
            {!plan && <p className="text-muted-foreground">{missing}</p>}
            {isLooking && <p className="text-muted-foreground">Looking at what will happen…</p>}
            {error && (
              <div role="alert" className="flex flex-wrap items-center gap-3 text-destructive-text">
                <span className="min-w-0 flex-1">{error}</span>
                <Button type="button" size="sm" variant="outline" className="min-tap-44" onClick={again}>
                  Look again
                </Button>
                <ReadAnew />
              </div>
            )}
            {look && look.problems.length > 0 && (
              <ul role="alert" className="space-y-1 text-destructive-text">
                {look.problems.map((problem) => (
                  <li key={problem}>{problem}</li>
                ))}
              </ul>
            )}
            {look && look.problems.length === 0 && (
              <>
                {isLate && <p className="font-medium">The board has changed meanwhile, and nothing was done. This is what would happen now:</p>}
                <div className="max-h-56 overflow-y-auto">
                  <Steps look={look} />
                </div>
                <p className="text-muted-foreground">All of it happens, or nothing.{look.copy && ' A backup is made before.'}</p>
              </>
            )}
          </section>
          {look && look.problems.length === 0 && active.length > 0 && (
            <div className="flex min-w-0 items-start gap-2 text-sm">
              <Checkbox id={agree} className="mt-0.5" checked={isSure} disabled={pending} onCheckedChange={(next) => setSure(next === true)} />
              <label htmlFor={agree} className="min-w-0 break-words">
                <Keys of={active} /> {active.length === 1 ? 'is' : 'are'} being worked on. Change {active.length === 1 ? 'it' : 'them'} anyway.
              </label>
            </div>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" className="min-tap-44" disabled={pending} onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" className="min-tap-44" disabled={!isReady || pending}>
              {pending ? 'Working…' : verb}
            </Button>
          </DialogFooter>
        </form>
        {isLeaving && <LoseTextDialog onLeave={onClose} onStay={() => setLeaving(false)} />}
      </DialogContent>
    </Dialog>
  )
}
