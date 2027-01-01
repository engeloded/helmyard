import { Button } from '@/components/ui/button'
import { useShownKeys } from '@/lib/keys/store'
import type { ChatAsk } from '@/api/client'
import type { Outbox } from './chatOutbox'

interface ChatQueueProps {
  texts: string[]
  outbox: Outbox
  /** What was asked for and is not done yet. */
  asked?: ChatAsk
}

/** ChatQueue shows the messages that the agent keeps until it reads them. Where there is no height
 *  for them its buttons are in the line above, beside Stop. */
export function ChatQueue({ texts, outbox, asked }: ChatQueueProps) {
  const sendKeys = useShownKeys()('send now')
  return (
    <section aria-label="Queued messages" className="rounded-md border border-dashed border-input bg-card px-3 pb-1 pt-2 text-sm [@container_(max-height:160px)]:absolute [@container_(max-height:160px)]:right-24 [@container_(max-height:160px)]:top-0 [@container_(max-height:160px)]:z-[1] [@container_(max-height:160px)]:border-0 [@container_(max-height:160px)]:bg-transparent [@container_(max-height:160px)]:p-0">
      <ul className="max-h-[min(9rem,calc(0.25*var(--chat-height)))] space-y-1.5 overflow-y-auto [@container_(max-height:160px)]:hidden">
        {texts.map((text, i) => (
          <li key={i} className="flex items-baseline gap-2.5">
            <span className="line-clamp-2 min-w-0 flex-1 whitespace-pre-wrap break-words">{text}</span>
            <span className="shrink-0 text-muted-foreground">Queued</span>
          </li>
        ))}
      </ul>
      <div className="flex flex-wrap items-center gap-x-1">
        <Button variant="ghost" size="sm" className="-ml-3 min-tap-44" disabled={asked !== undefined} onClick={() => void outbox.ask('send')}>
          {asked === 'send' ? 'Sending…' : texts.length > 1 ? 'Send all now' : 'Send now'}
          {sendKeys && <kbd className="ml-2 hidden rounded border border-border px-1 font-mono text-[11px] font-normal text-muted-foreground pointer-fine:inline">{sendKeys}</kbd>}
        </Button>
        <Button variant="ghost" size="sm" className="min-tap-44" disabled={asked !== undefined} onClick={() => void outbox.ask('back')}>
          {asked === 'back' ? 'Taking back…' : texts.length > 1 ? 'Take all back' : 'Take back'}
        </Button>
        <p className="min-w-[min(100%,14rem)] flex-1 pb-1 text-xs text-muted-foreground [@container_(max-height:320px)]:hidden">
          Send now cuts off what the agent writes. A running command goes on.
        </p>
      </div>
    </section>
  )
}
