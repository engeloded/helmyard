import { memo, useEffect, useRef, type MouseEvent } from 'react'
import { X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Sheet, SheetContent, SheetDescription, SheetTitle } from '@/components/ui/sheet'
import { useBackLayer } from '@/lib/backLayers'
import { useHeightAboveKeyboard } from '@/lib/useHeightAboveKeyboard'
import { useWideScreen } from '@/lib/useWideScreen'
import { MAX_ANSWER } from './chatAnswer'
import { commentOn, quoteOf, type BesideFile } from './besideFile'
import type { Outbox, OutboxState } from './chatOutbox'
import { ChatText } from './ChatText'
import { showHidden } from './showHidden'
import { Tip } from '@/components/ui/tip'

interface ChatBesidePanelProps {
  outbox: Outbox
  box: OutboxState
  file: BesideFile
  /** The agent could take a message. */
  canWrite: boolean
  /** It works, or a message is on its way. */
  isBusy: boolean
  onClose: () => void
}

/** ChatBesidePanel is the file that the agent shows the user, to read and to comment on. It stands
 *  beside the conversation where there is room, and over it on a phone. */
export function ChatBesidePanel(props: ChatBesidePanelProps) {
  const { file, onClose } = props
  // The text mostly begins with its own title.
  const name = file.plan ? 'Plan' : file.name
  const isWide = useWideScreen()
  const panel = useRef<HTMLDivElement>(null)
  const height = useHeightAboveKeyboard('[data-beside]')
  useBackLayer(isWide, onClose)
  if (isWide) {
    return (
      <aside data-beside aria-label={name} className="flex w-[min(40%,34rem)] shrink-0 flex-col border-l border-border bg-card/40">
        <div className="flex items-center gap-2 border-b border-border py-1.5 pl-5 pr-2">
          <h2 className="min-w-0 flex-1 truncate text-sm font-semibold">{name}</h2>
          <Tip label="Close">
            <Button variant="ghost" size="sm" className="min-tap-44 h-9 w-9 shrink-0 p-0" aria-label="Close" onClick={onClose}>
              <X className="h-4 w-4" />
            </Button>
          </Tip>
        </div>
        <Content {...props} />
      </aside>
    )
  }
  return (
    <Sheet open onOpenChange={(open) => !open && onClose()}>
      <SheetContent
        ref={panel}
        side="top"
        data-beside
        tabIndex={-1}
        // The keyboard covers the page, so the sheet ends above it.
        style={{ height: height ?? '100dvh' }}
        className="flex flex-col gap-0 pt-[env(safe-area-inset-top)] outline-none [&>button:last-child]:top-[calc(env(safe-area-inset-top)+2px)]"
        // A field with the focus would open the keyboard over what there is to read.
        onOpenAutoFocus={(e) => {
          e.preventDefault()
          panel.current?.focus()
        }}
      >
        <div className="flex h-12 shrink-0 items-center border-b border-border pl-4 pr-14">
          <SheetTitle className="truncate text-sm font-semibold">{name}</SheetTitle>
          <SheetDescription className="sr-only">A file that the agent shows you.</SheetDescription>
        </div>
        <Content {...props} afterStart={onClose} />
      </SheetContent>
    </Sheet>
  )
}

function Content({ outbox, box, file, canWrite, isBusy, afterStart }: ChatBesidePanelProps & { afterStart?: () => void }) {
  const { words, quote } = box.beside ?? { words: '', quote: '' }
  const isSending = box.outgoing?.apart !== undefined && box.outgoing.state === 'sending'
  const said = box.besideNotice ?? (isSending ? { text: 'Sending…', calm: true } : null)
  const picked = useRef<HTMLElement | null>(null)

  const mark = (el: HTMLElement | null) => {
    picked.current?.removeAttribute('data-picked')
    picked.current = el
    el?.setAttribute('data-picked', '')
  }
  const pick = (el: HTMLElement | null) => {
    mark(el)
    outbox.comment({ quote: el ? ownText(el) : '' })
  }
  // Another text has no place that was picked. What it said is still in the comment.
  useEffect(() => {
    picked.current?.removeAttribute('data-picked')
    picked.current = null
  }, [file.version])

  const onPick = (e: MouseEvent) => {
    const at = e.target instanceof Element ? e.target : null
    const selection = document.getSelection()
    if (!canWrite || !at || at.closest('a, button') || (selection && !selection.isCollapsed)) return
    const place = at.closest<HTMLElement>('[data-line], li, p, h3, h4, h5, pre, tr')
    if (place && ownText(place)) pick(place === picked.current ? null : place)
  }

  const comment = () => {
    mark(null)
    void outbox.sendApart({ text: commentOn(file, words, quote), comment: { words, quote } })
  }
  const start = async () => {
    if (await outbox.sendApart({ start: file.version })) afterStart?.()
  }

  return (
    <>
      <div onClick={onPick} className="min-h-0 flex-1 select-text overflow-y-auto overscroll-contain px-4 py-4 md:px-5 [&_[data-picked]]:rounded-sm [&_[data-picked]]:bg-accent [&_[data-picked]]:outline [&_[data-picked]]:outline-4 [&_[data-picked]]:outline-accent">
        {file.markdown ? <ChatText text={file.text} /> : <Lines text={file.text} />}
      </div>
      {canWrite && (
        <div className="max-h-[60%] shrink-0 space-y-2 overflow-y-auto border-t border-border px-4 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-3 md:px-5">
          {quote && (
            <div className="flex items-center gap-1 rounded-md bg-muted pl-3 text-[13px] text-muted-foreground">
              <span className="min-w-0 flex-1 truncate">About “{quote}”</span>
              <Tip label="Comment on all of it">
                <Button variant="ghost" size="sm" className="min-tap-44 h-9 w-9 shrink-0 p-0" aria-label="Comment on all of it" onClick={() => pick(null)}>
                  <X className="h-3.5 w-3.5" />
                </Button>
              </Tip>
            </div>
          )}
          <textarea
            rows={1}
            aria-label="Comment"
            placeholder={quote ? 'What about it?' : 'Comment, or tap a line first'}
            maxLength={MAX_ANSWER}
            value={words}
            onChange={(e) => outbox.comment({ words: e.target.value })}
            className="block max-h-40 min-h-11 w-full resize-none rounded-md border border-input bg-background px-3 py-2.5 text-base leading-normal [field-sizing:content] placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          />
          {said && <p role={said.calm ? 'status' : 'alert'} className={said.calm ? 'text-sm text-muted-foreground' : 'text-sm text-warning-foreground'}>{said.text}</p>}
          <div className="flex gap-2">
            <Button size="sm" variant={file.waiting ? 'outline' : 'default'} className="min-tap-44 flex-1" disabled={isSending || !words.trim()} onClick={comment}>
              Send comment
            </Button>
            {file.waiting && (
              // Who has written a comment wants it heard first.
              <Button size="sm" className="min-tap-44 flex-1" disabled={isSending || isBusy || words.trim() !== ''} onClick={() => void start()}>
                Start
              </Button>
            )}
          </div>
        </div>
      )}
    </>
  )
}

/** What a place says itself, without the list below it. */
function ownText(el: HTMLElement): string {
  const own = el.cloneNode(true) as HTMLElement
  own.querySelectorAll('ul, ol').forEach((list) => list.remove())
  return quoteOf(own.textContent ?? '')
}

const Lines = memo(function Lines({ text }: { text: string }) {
  return (
    <div dir="ltr" className="whitespace-pre-wrap break-words font-mono text-[13px] leading-relaxed">
      {text.replace(/\n$/, '').split('\n').map((line, n) => (
        <div key={n} data-line className="min-h-[1lh]">{showHidden(line)}</div>
      ))}
    </div>
  )
})
