import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { TaskBoard } from '@/api/tasks'
import type { Asking } from '@/hooks/useTaskChanges'
import { labelOf } from '@/lib/tasks/fields'

const Value = ({ title, text }: { title: string; text: string }) => (
  <div className="min-w-0 space-y-1">
    <dt className="text-xs font-medium text-muted-foreground">{title}</dt>
    <dd className="max-h-40 overflow-y-auto whitespace-pre-wrap break-words rounded-lg border border-border bg-background px-3 py-2 text-sm">{text || <em className="text-muted-foreground">nothing</em>}</dd>
  </div>
)

interface QuestionsProps {
  asking: Asking | null
  board?: TaskBoard
  /** The page is being left, maybe with Back. A question of then is not closed by Back: its own step
   *  in the history would come in the middle of that. */
  isLeaving?: boolean
}

/** What the user has to decide before a change goes on. */
export function TaskQuestions({ asking, board, isLeaving = false }: QuestionsProps) {
  if (!asking) return null
  if (asking.kind === 'active') {
    const one = asking.keys.length === 1
    return (
      <Dialog key={asking.n} open backCloses={!isLeaving} onOpenChange={(open) => !open && asking.answer(false)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{one ? `${asking.keys[0]} is being worked on` : 'Some of these are being worked on'}</DialogTitle>
            <DialogDescription>
              {one ? 'A change now can surprise whoever works on it.' : `A change now can surprise whoever works on ${asking.keys.join(', ')}.`}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" className="min-tap-44" onClick={() => asking.answer(false)}>
              Leave {one ? 'it' : 'them'} as {one ? 'it is' : 'they are'}
            </Button>
            <Button className="min-tap-44" onClick={() => asking.answer(true)}>
              Change {one ? 'it' : 'them'} anyway
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    )
  }
  const { key, conflict } = asking
  const field = board?.fields.find(({ id }) => id === conflict.field)
  const name = field?.name ?? conflict.field
  return (
    <Dialog key={asking.n} open backCloses={!isLeaving} onOpenChange={(open) => !open && asking.answer('later')}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Somebody else changed this</DialogTitle>
          <DialogDescription>
            {name} of {key} is no longer what you saw. Nothing was written.
          </DialogDescription>
        </DialogHeader>
        <dl className="space-y-3">
          {/* A digest stands for a value that cannot be shown as it is. */}
          {!conflict.from.startsWith('sha256:') && <Value title="You saw" text={labelOf(field, conflict.from)} />}
          <Value title="There now" text={labelOf(field, conflict.now)} />
          <Value title="You wrote" text={labelOf(field, conflict.to)} />
        </dl>
        <DialogFooter>
          <Button variant="outline" className="min-tap-44" onClick={() => asking.answer('theirs')}>
            Keep what is there
          </Button>
          <Button className="min-tap-44" onClick={() => asking.answer('mine')}>
            Write mine
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

/** Asked before a text that is not saved is lost. */
export function LoseTextDialog({ what = 'What you wrote', onLeave, onStay }: { what?: string; onLeave: () => void; onStay: () => void }) {
  // Not closed by Back: it comes up in the middle of one, which the router takes back itself.
  return (
    <Dialog open backCloses={false} onOpenChange={(open) => !open && onStay()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Leave without saving?</DialogTitle>
          <DialogDescription>{what} is not saved, and would be lost.</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" className="min-tap-44" onClick={onStay}>
            Stay
          </Button>
          <Button variant="destructive" className="min-tap-44" onClick={onLeave}>
            Leave
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
