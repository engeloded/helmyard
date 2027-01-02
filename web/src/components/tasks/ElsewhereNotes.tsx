import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { dropKept, keptTyped, onTaken, readAnew, useIsRefused } from '@/lib/tasks/origins'
import { useShell } from '@/routes/shellContext'

/** Stands beside the error of a write, and shows only when it was refused because the tickets come from elsewhere
 *  now and something typed keeps the page from reading anew by itself. */
export function ReadAnew() {
  const isRefused = useIsRefused()
  if (!isRefused) return null
  return (
    <Button type="button" variant="outline" size="sm" className="min-tap-44 text-foreground" onClick={readAnew}>
      Read the tickets anew
    </Button>
  )
}

/** What was typed before the page was loaded anew, until the user closes it. Also says that a refused page read
 *  the new tickets by itself. */
export function ElsewhereNotes() {
  const { toast } = useShell()
  const [kept, setKept] = useState(keptTyped)
  useEffect(
    () => onTaken((project) => toast({ title: `The tickets of ${project} come from somewhere else now`, description: 'Nothing was written. They were read anew.', variant: 'warning' })),
    [toast],
  )
  if (kept.length === 0) return null
  const close = () => {
    dropKept()
    setKept([])
  }
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(kept.map(({ label, text }) => `${label}:\n${text}`).join('\n\n'))
      toast({ title: 'The text is copied' })
    } catch {
      toast({ title: 'The text could not be copied', description: 'Select it and copy it.', variant: 'destructive' })
    }
  }
  return (
    // Only its buttons close it: a slip beside it would lose the only copy.
    <Dialog open backCloses={false} onOpenChange={() => {}}>
      <DialogContent noClose>
        <DialogHeader>
          <DialogTitle>What you had typed</DialogTitle>
          <DialogDescription>The tickets come from somewhere else now, and none of this was written. Copy what you want to keep.</DialogDescription>
        </DialogHeader>
        <dl className="max-h-[50vh] space-y-3 overflow-y-auto text-sm">
          {kept.map(({ label, text }, i) => (
            <div key={i} className="min-w-0 space-y-1">
              <dt className="break-words text-xs font-medium text-muted-foreground">{label}</dt>
              <dd className="select-text whitespace-pre-wrap break-words rounded-lg border border-border bg-background px-3 py-2">{text}</dd>
            </div>
          ))}
        </dl>
        <DialogFooter>
          <Button variant="outline" className="min-tap-44" onClick={close}>
            Close and drop it
          </Button>
          <Button autoFocus className="min-tap-44" onClick={() => void copy()}>
            Copy all
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
