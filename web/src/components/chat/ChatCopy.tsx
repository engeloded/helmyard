import { useContext } from 'react'
import { Check, Copy, X } from 'lucide-react'
import { getChatEntry } from '@/api/client'
import type { ChatEntry } from '@/api/types'
import { cn } from '@/lib/utils'
import { ChatSession } from './ChatPhotos'
import { ChatAgent } from './chatSubagents'
import { useCopy } from './useCopy'

/** CopyButton says on itself what became of the copy. */
export function CopyButton({ text, what }: { text: string; what: string }) {
  const { copying, copy } = useCopy()
  return (
    <button
      type="button"
      className="min-tap-44 rounded-sm px-2.5 py-1 text-[13px] hover:bg-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      aria-label={copying.says ? undefined : `Copy ${what}`}
      onClick={() => void copy(text)}
    >
      <span aria-live="polite">{copying.says || 'Copy'}</span>
    </button>
  )
}

const ICONS = { '': Copy, loading: Copy, loaded: Copy, copied: Check, failed: X }

interface CopyMessageProps {
  /** The entries that are one message to the reader. */
  entries: ChatEntry[]
  conversation: string
  /** "your message". */
  what: string
  className?: string
}

/** CopyMessage copies a whole message as it was written. Its words lie over what is beside it, so
 *  that nothing moves. A mouse finds it on the message, a finger always. */
export function CopyMessage({ entries, conversation, what, className }: CopyMessageProps) {
  const sessionId = useContext(ChatSession)
  const agent = useContext(ChatAgent)
  const { copying, copy } = useCopy()
  const Icon = ICONS[copying.is]
  const whole = async () => {
    const load = (entry: ChatEntry) => (entry.cut ? getChatEntry(sessionId, conversation, entry.id, agent) : entry)
    const all = await Promise.all(entries.map(load)).catch(() => {
      throw new Error('Could not load it')
    })
    if (all.some((entry) => entry.cut)) throw new Error('Too long to copy')
    return textOf(all)
  }
  return (
    <button
      type="button"
      aria-label={copying.says ? undefined : `Copy ${what}`}
      aria-busy={copying.is === 'loading'}
      onClick={() => void copy(entries.some((entry) => entry.cut) ? whole : textOf(entries))}
      className={cn(
        'relative grid h-6 w-7 select-none place-items-center rounded-sm text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
        "pointer-coarse:after:absolute pointer-coarse:after:-inset-x-2 pointer-coarse:after:content-['']",
        !copying.is && 'pointer-fine:opacity-0 pointer-fine:focus-visible:opacity-100 pointer-fine:group-hover/row:opacity-100',
        className,
      )}
    >
      <Icon aria-hidden="true" className="h-[15px] w-[15px]" />
      <span aria-live="polite" className="absolute right-full top-0 whitespace-nowrap bg-inherit pl-2 pr-1 text-[13px] font-normal leading-6 empty:hidden">
        {copying.says}
      </span>
    </button>
  )
}

const textOf = (entries: ChatEntry[]) => entries.map((entry) => entry.text ?? '').join('\n\n')
