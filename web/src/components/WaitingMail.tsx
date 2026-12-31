import { useEffect, useState } from 'react'
import { Mail } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { cancelMessage, getMessage, listMessages } from '@/api/client'
import type { SessionMessage } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'
import { formatRelative, formatTime } from '@/lib/relativeTime'
import { waitingCount } from '@/lib/waitingCount'

/** What waits for a session. The snapshot has it for a live one. One that a reboot closed is not
 *  there, and its messages are asked for. */
export function useWaitingMail(sessionId: string, live: SessionMessage[] | undefined, ended: boolean, moment?: string): SessionMessage[] {
  const [asked, setAsked] = useState<{ id: string; items: SessionMessage[] } | null>(null)
  useEffect(() => {
    if (!ended) return
    let ignore = false
    listMessages(sessionId)
      .then((items) => {
        if (!ignore) setAsked({ id: sessionId, items: items.filter((m) => m.to === sessionId && m.state === 'waiting') })
      })
      .catch(() => {
        // The page says already when the daemon cannot be reached.
      })
    return () => {
      ignore = true
    }
  }, [sessionId, ended, moment])
  if (!ended) return live ?? []
  return asked?.id === sessionId ? asked.items : []
}

const senderOf = (m: Pick<SessionMessage, 'kind' | 'from' | 'from_name'>) =>
  m.kind === 'notice' ? 'SessionBay' : m.from ? (m.from_name ?? m.from) : 'a program'

/** WaitingMail is a button that says how many messages of other sessions wait to be typed into this
 *  one. The list opens over the page, so that it never changes the terminal's size. */
export function WaitingMail({ messages }: { messages: SessionMessage[] }) {
  const [open, setOpen] = useState(false)
  if (messages.length === 0 && !open) return null
  return (
    <>
      <Button size="sm" variant="ghost" className="min-tap-44 h-7 gap-1.5 px-2 text-xs" aria-haspopup="dialog" onClick={() => setOpen(true)}>
        <Mail aria-hidden="true" className="h-3.5 w-3.5" />
        {waitingCount(messages.length)}
      </Button>
      <Sheet open={open} onOpenChange={setOpen}>
        <SheetContent side="right" className="flex w-full max-w-md flex-col gap-0 p-0">
          <SheetHeader className="border-b border-border px-4 py-3 pr-16">
            <SheetTitle className="text-base">Messages from other sessions</SheetTitle>
            <SheetDescription className="text-[13px]">Each is typed in once the agent has finished its turn and its input box is empty.</SheetDescription>
          </SheetHeader>
          <div className="flex-1 overflow-y-auto px-3 py-3">
            {messages.length === 0 && <p className="px-1 text-sm text-muted-foreground">Nothing waits any more.</p>}
            <ul className="space-y-2" aria-label="Messages that wait">
              {messages.map((m) => (
                <WaitingMessage key={m.id} message={m} />
              ))}
            </ul>
          </div>
        </SheetContent>
      </Sheet>
    </>
  )
}

function WaitingMessage({ message }: { message: SessionMessage }) {
  const [text, setText] = useState<string | null>(null)
  const [problem, setProblem] = useState('')
  const [cancelling, setCancelling] = useState(false)
  const show = async () => {
    setProblem('')
    try {
      setText((await getMessage(message.id)).text ?? 'It has just been typed in or taken back.')
    } catch (error) {
      setProblem(errorMessage(error))
    }
  }
  const cancel = async () => {
    setProblem('')
    setCancelling(true) // until the snapshot drops it
    try {
      await cancelMessage(message.id)
    } catch (error) {
      setProblem(errorMessage(error))
      setCancelling(false)
    }
  }
  return (
    <li className="glass space-y-1.5 rounded-2xl px-4 py-3">
      <div className="flex items-baseline gap-2">
        <span className="min-w-0 truncate text-[15px] font-semibold">From {senderOf(message)}</span>
        <time dateTime={message.created_at} title={formatTime(message.created_at)} className="ml-auto shrink-0 text-[13px] tabular-nums text-muted-foreground">
          {formatRelative(message.created_at)}
        </time>
      </div>
      <p className="break-words text-sm first-letter:uppercase">{message.says}</p>
      <p className="text-xs text-muted-foreground">Given up at {formatTime(message.expires_at)}</p>
      {text !== null && <div className="max-h-72 overflow-y-auto whitespace-pre-wrap break-words rounded-xl border border-border px-3 py-2 text-sm">{text}</div>}
      {problem && (
        <p role="alert" className="text-xs text-destructive-text">
          {problem}
        </p>
      )}
      <div className="flex gap-1">
        {text === null && (
          <Button size="sm" variant="outline" className="min-tap-44 h-8 text-xs" onClick={() => void show()}>
            Show text
          </Button>
        )}
        {message.state === 'waiting' && (
          <Button size="sm" variant="ghost" className="min-tap-44 h-8 text-xs text-destructive-text" disabled={cancelling} onClick={() => void cancel()}>
            {cancelling ? 'Cancelled' : 'Cancel message'}
          </Button>
        )}
      </div>
    </li>
  )
}
