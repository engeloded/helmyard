import { useRef } from 'react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'

interface ChatGoBackProps {
  open: boolean
  /** Why nothing can be sent now, null when it can. */
  blocked: string | null
  /** How many messages of the user came after the edited one, as far as the page knows. */
  later: number
  /** How many subagents run. */
  subagents: number
  onClose: () => void
  onSend: () => void
}

/** ChatGoBack asks once before an edited message is sent, and says what is lost. */
export function ChatGoBack({ open, blocked, later, subagents, onClose, onSend }: ChatGoBackProps) {
  const go = useRef<HTMLButtonElement>(null)
  return (
    <Dialog open={open} onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        // Enter sends. While that cannot be, the first button has the focus as usual.
        onOpenAutoFocus={(e) => {
          if (blocked !== null) return
          e.preventDefault()
          go.current?.focus()
        }}
      >
        <DialogHeader>
          <DialogTitle>Go back and send?</DialogTitle>
          <DialogDescription>
            The agent forgets your earlier message and all that came after it{later > 0 && `, also ${later === 1 ? 'your later message' : `your ${later} later messages`}`}. {subagents === 0 ? 'Work that it runs in the background' : `Its ${subagents === 1 ? 'running subagent' : `${subagents} running subagents`} and other work in the background`} can stop. Then it answers your new message. Files stay as they are now.
          </DialogDescription>
        </DialogHeader>
        {blocked && <p role="status" className="text-sm text-muted-foreground">{blocked}</p>}
        <DialogFooter className="gap-2 sm:gap-0">
          <Button variant="outline" className="min-tap-44" onClick={onClose}>Cancel</Button>
          <Button
            ref={go}
            className="min-tap-44"
            // The Enter that opened this may still be held down.
            onKeyDown={(e) => e.repeat && e.preventDefault()}
            disabled={blocked !== null}
            onClick={() => {
              onClose()
              onSend()
            }}
          >
            Go back and send
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
