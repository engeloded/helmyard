import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import type { ActionPrompt } from '@/api/types'
import type { TicketStart } from '@/hooks/useActionPrompt'
import { sessionLabel } from '@/lib/sessionName'
import { useShell } from '@/routes/shellContext'

/** Says that the ticket has sessions already, with the way to them. Another can still start. */
export function RunningNote({ ticket, onFollow }: { ticket: TicketStart['ticket']; onFollow: () => void }) {
  const { snapshot } = useShell()
  if (ticket.session_ids.length === 0) return null
  return (
    <p className="text-sm text-muted-foreground">
      This ticket has a running session:{' '}
      {ticket.session_ids.map((id) => {
        const session = snapshot?.sessions.find((s) => s.id === id)
        return (
          <Link
            key={id}
            to="/sessions/$sessionId"
            params={{ sessionId: id }}
            onClick={onFollow}
            className="mr-2 inline-flex min-tap-44 items-center break-all text-foreground underline underline-offset-2"
          >
            {session ? sessionLabel(session) : 'open it'}
          </Link>
        )
      })}
    </p>
  )
}

/** What the user should know of an action's prompt before starting it. */
export function PromptNotes({ answer, offerAction, onUseAction }: { answer: ActionPrompt | null; offerAction: boolean; onUseAction: () => void }) {
  return (
    <>
      {answer?.uses.includes('title') && (
        <p role="alert" className="text-xs text-warning-foreground">
          This prompt holds text from the ticket, which other people can write. Read it before you start.
        </p>
      )}
      {answer && answer.unfilled.length > 0 && (
        <p className="text-xs text-warning-foreground">
          Nothing is known for {answer.unfilled.map((name) => `{${name.replace(/[{}]/g, '')}}`).join(', ')}; it is still in the prompt.
        </p>
      )}
      {offerAction && (
        <Button type="button" size="sm" variant="outline" className="min-tap-44" onClick={onUseAction}>
          Use the action's prompt
        </Button>
      )}
    </>
  )
}
