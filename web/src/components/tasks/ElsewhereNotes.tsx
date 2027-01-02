import { useEffect } from 'react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { dropKept, onEnd, useKept } from '@/lib/tasks/origins'
import { useShell } from '@/routes/shellContext'

/** Says that the tickets of a project come from somewhere else now, and shows what was typed for the old source until
 *  the user closes it. */
export function ElsewhereNotes() {
  const { toast } = useShell()
  const kept = useKept()
  useEffect(
    () =>
      onEnd((project, isKept) => {
        if (!isKept) toast({ title: `The tickets of ${project} were read anew`, description: 'They come from somewhere else now, or a board of them cannot be used. What was open is closed.', variant: 'warning' })
      }),
    [toast],
  )
  if (kept.length === 0) return null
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
          <DialogDescription>The tickets come from somewhere else now, or their board cannot be used. None of this is known to be saved. Copy what you want to keep.</DialogDescription>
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
          <Button variant="outline" className="min-tap-44" onClick={dropKept}>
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
