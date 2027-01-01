import { X } from 'lucide-react'
import { Tip } from '@/components/ui/tip'
import { printChord, sayChord } from '@/lib/keys/chord'
import type { Key } from '@/lib/keys/registry'
import { readKey, type Keyboard } from '@/lib/keys/rules'
import { cn } from '@/lib/utils'

const WHEN = { app: 'app', page: 'not in a terminal', terminal: 'in a terminal' }

interface Props {
  value: Key
  keyboard: Keyboard
  /** It works in the window at hand. */
  works: boolean
  /** What it is a key of, for the name of its cross. */
  title: string
  onRemove: () => void
}

/** One key of a command, with a cross. */
export function KeyChip({ value, keyboard, works, title, onRemove }: Props) {
  const { when, chord } = readKey(value)
  const words = sayChord(chord, keyboard === 'mac')
  return (
    <li className={cn('inline-flex min-h-8 items-center rounded-lg border border-border bg-background pl-2.5', !works && 'border-dashed')}>
      <kbd className={cn('font-sans text-sm font-medium', !works && 'text-muted-foreground')}>
        <span aria-hidden="true">{printChord(chord, keyboard === 'mac')}</span>
        <span className="sr-only">{words}</span>
      </kbd>
      {when && <span className="ml-1.5 text-xs text-muted-foreground">{WHEN[when]}</span>}
      <Tip label="Remove">
        <button
          type="button"
          aria-label={`Remove ${words} from ${title}`}
          onClick={onRemove}
          className="min-tap-44 ml-1 inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <X aria-hidden="true" className="h-3.5 w-3.5" />
        </button>
      </Tip>
    </li>
  )
}
