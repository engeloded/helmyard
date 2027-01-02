import { useEffect, useId, useLayoutEffect, useRef, useState, useSyncExternalStore, type ClipboardEvent, type KeyboardEvent, type ReactNode } from 'react'
import { ImagePlus, SquareTerminal, TriangleAlert, X } from 'lucide-react'
import { getUploadedChatPhoto } from '@/api/client'
import type { ChatCommand, ChatRefusal, WaitingLine } from '@/api/types'
import { Button } from '@/components/ui/button'
import { useShortcut } from '@/lib/keys/hear'
import { cn } from '@/lib/utils'
import { useBackLayer } from '@/lib/backLayers'
import { useCoarsePointer } from '@/lib/useCoarsePointer'
import { ChatCommandList, optionId } from './ChatCommandList'
import type { ContextRoom } from './ChatContext'
import { ChatQueue } from './ChatQueue'
import { useCompletion, type Catalogue } from './chatCommands'
import { PhotoLink } from './PhotoLink'
import { isShellLine } from './shellLine'
import { formatDuration } from './chatBlocks'
import { useNow } from './useNow'
import { MAX_PHOTOS, NO_PHOTOS, type Outbox, type OutboxState, type Outgoing, type ShellRun } from './chatOutbox'
import { Tip } from '@/components/ui/tip'

interface ChatComposerProps {
  sessionId: string
  outbox: Outbox
  box: OutboxState
  /** Why nothing can be sent now, null when it can. */
  blocked: string | null
  /** What the agent has yet to read. */
  queued: string[]
  /** The agent does not tell whether it has read what was queued from here. */
  queueUnknown?: boolean
  /** The agent works, so it queues a message unless it is to read it `now`. */
  onSend: (now: boolean) => void
  /** The command that waits until the agent is free. */
  line?: WaitingLine | null
  onTerminal: () => void
  /** What a usage limit did to the session, said above the box. Sending stays possible. */
  paused?: string
  placeholder?: string
  /** Beside the button for photos. */
  tools?: ReactNode
  catalogue: Catalogue
  /** The button for the commands. On a narrow screen it has the photos too. */
  menu: (box: { write: (command: string) => void; focus: () => void; addPhoto?: () => void }) => ReactNode
  /** Beside Send. */
  meter?: (room: ContextRoom) => ReactNode
}

/** ChatComposer is where the user writes to the agent. */
export function ChatComposer({ sessionId, outbox, box, blocked, queued, queueUnknown, line, onSend, onTerminal, paused, placeholder, tools, catalogue, menu, meter }: ChatComposerProps) {
  const touch = useCoarsePointer()
  const input = useRef<HTMLTextAreaElement>(null)
  const files = useRef<HTMLInputElement>(null)
  const written = box.text.trim() !== '' || box.photos.length > 0
  // What takes the place of an earlier message is a message.
  const shell = !box.editing && !box.literal && isShellLine(box.text)
  const withPhotos = shell && box.photos.length + box.uploading > 0
  const ready = written && !(shell && box.text.trim() === '!') && !withPhotos && !blocked && !box.outgoing && box.uploading === 0

  // One that was queued just now may not be in the conversation yet.
  const says = [box.notice?.text, box.gone?.notice].filter(Boolean).join(' ')
  const waiting = box.outgoing?.state === 'queued' && queued.length === 0 ? [describe(box.outgoing)] : queued

  const listId = useId()
  const [caret, setCaret] = useState(0)
  const completion = useCompletion(catalogue, box.text, caret)
  const offers = completion.options.length > 0
  useBackLayer(offers, completion.close)

  // Set once the new text is in the box.
  const nextCaret = useRef<number | null>(null)
  /** Agents read a command only at the start of a message. */
  const writeCommand = (name: string) => {
    const text = `${name} ${box.text}`
    nextCaret.current = name.length + 1
    outbox.write(text)
    input.current?.focus()
  }
  const narrow = useNarrow(NARROW)
  const fullOfPhotos = box.photos.length + box.uploading >= MAX_PHOTOS
  const choose = (command: ChatCommand) => {
    const next = completion.complete(command)
    nextCaret.current = next.caret
    outbox.write(next.text)
  }
  useLayoutEffect(() => {
    if (nextCaret.current === null) return
    input.current?.setSelectionRange(nextCaret.current, nextCaret.current)
    setCaret(nextCaret.current)
    nextCaret.current = null
  }, [box.text])

  // As high as its text, up to max-height.
  useLayoutEffect(() => {
    const el = input.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = `${el.scrollHeight}px`
  }, [box.text])

  // The keyboard of a phone opens only while the tap on Edit is handled.
  const edited = box.editing?.entry
  const wasEdited = useRef(edited)
  useLayoutEffect(() => {
    if (edited && edited !== wasEdited.current) {
      input.current?.focus()
      input.current?.setSelectionRange(input.current.value.length, input.current.value.length)
    }
    wasEdited.current = edited
  }, [edited])

  const send = (now = false) => {
    if (ready) onSend(now)
    else if (now && !written && waiting.length > 0) void outbox.ask('send')
  }

  const onKeyDown = (e: KeyboardEvent) => {
    // An Enter that ends the composition of a character is not one for the message.
    if (e.nativeEvent.isComposing || e.keyCode === 229) return
    if (offers && !e.metaKey && !e.ctrlKey && !e.altKey && !e.shiftKey) {
      const option = completion.options[completion.active]
      const act = {
        ArrowDown: () => completion.move(1),
        ArrowUp: () => completion.move(-1),
        Escape: completion.close,
        Tab: () => choose(option),
        // A name that is written in full is sent.
        Enter: touch || box.text.trim() === option.name ? undefined : () => choose(option),
      }[e.key]
      if (act) {
        e.preventDefault()
        act()
        return
      }
    }
    if (e.key === 'Escape' && box.editing) {
      e.preventDefault()
      outbox.cancelEdit()
      return
    }
    if (e.key !== 'Enter') return
    if (touch || e.shiftKey || e.altKey || e.metaKey || e.ctrlKey) return
    e.preventDefault()
    send()
  }
  useShortcut({ command: 'send now', act: () => send(true), at: (target) => target !== null && target === input.current })

  const onPaste = (e: ClipboardEvent) => {
    const photos = Array.from(e.clipboardData.files).filter((f) => f.type.startsWith('image/'))
    // Copied text can come with a picture of itself.
    if (photos.length === 0 || e.clipboardData.getData('text/plain')) return
    e.preventDefault()
    void outbox.addPhotos(photos)
  }

  const photoButton = (
    <Tip label="Add a photo">
      <Button
        variant="ghost"
        size="sm"
        className="min-tap-44 h-9 w-9 shrink-0 p-0"
        aria-label="Add a photo"
        disabled={fullOfPhotos}
        onClick={() => files.current?.click()}
      >
        <ImagePlus className="h-4 w-4" />
      </Button>
    </Tip>
  )

  return (
    <div data-chat-box className="flex min-h-0 flex-col">
      <div className="min-h-0 space-y-2 [@container_(max-height:320px)]:overflow-y-auto [&>:last-child]:mb-2">
        {paused && <p className="text-sm text-warning-foreground">{paused}</p>}
        {box.outgoing?.state === 'unsure' && <Unsure outgoing={box.outgoing} outbox={outbox} onTerminal={onTerminal} />}
        {queueUnknown && waiting.length === 0 && (
          <p role="status" className="text-xs text-muted-foreground">Queued messages can’t be read now.</p>
        )}
        {waiting.length > 0 && <ChatQueue texts={waiting} outbox={outbox} asked={box.pending?.ask} />}
        {box.outgoing?.state === 'sending' && (
          <div role="status" className="flex items-center gap-2.5 rounded-md border border-dashed border-input bg-card px-3 py-[7px] text-sm">
            <span className="min-w-0 flex-1 truncate">{describe(box.outgoing)}</span>
            <span className="shrink-0 text-muted-foreground">{box.outgoing.edit ? 'Going back…' : box.outgoing.shell ? 'Starting…' : 'Sending…'}</span>
          </div>
        )}
        {box.shell && <Running run={box.shell} />}
        {line && <Waiting key={line.id} line={line} outbox={outbox} />}
        {(says || (written && blocked)) && (
          <div className={cn('flex flex-wrap items-center gap-x-2.5', !says && '[@container_(max-height:160px)]:hidden')}>
            <p role="status" className={cn('min-w-[min(100%,14rem)] flex-1 break-words text-sm', box.gone || (box.notice && !box.notice.calm) ? 'text-warning-foreground' : 'text-muted-foreground')}>
              {says || blocked}
            </p>
            {box.notice?.confirm && <Confirm command={box.notice.confirm} catalogue={catalogue} outbox={outbox} />}
            {box.notice?.inTerminal && (
              <Button variant="ghost" size="sm" className="min-tap-44 shrink-0" onClick={onTerminal}>
                Open Terminal
              </Button>
            )}
          </div>
        )}
      </div>
      <div className="glass relative shrink-0 rounded-[1.75rem] border border-input bg-card/80 p-1.5 [@media_(max-height:240px)_and_(pointer:fine)]:p-0.5 focus-within:border-ring focus-within:ring-1 focus-within:ring-ring">
        {box.editing && (
          <p className="truncate border-b border-border px-2.5 pb-1 text-xs text-muted-foreground [@container_(max-height:320px)]:sr-only">
            Editing your message{box.editing.at && ` from ${new Date(box.editing.at).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })}`}
          </p>
        )}
        {shell && (
          <p role="status" className="flex items-center gap-2 border-b border-border px-2.5 pb-1.5 pt-0.5 text-sm font-medium text-warning-foreground">
            <SquareTerminal aria-hidden="true" className="h-4 w-4 shrink-0" />
            <span className={cn(!withPhotos && '[@container_(max-height:320px)]:sr-only')}>{withPhotos ? NO_PHOTOS : 'Runs as a command in the session’s folder'}</span>
          </p>
        )}
        {offers && <ChatCommandList id={listId} completion={completion} onChoose={choose} />}
        <textarea
          ref={input}
          rows={1}
          aria-label="Message"
          placeholder={placeholder ?? (narrow ? 'Message' : 'Message the agent')}
          value={box.text}
          {...(shell && AS_TYPED)}
          enterKeyHint={touch ? 'enter' : 'send'}
          aria-autocomplete="list"
          aria-controls={offers ? listId : undefined}
          aria-activedescendant={offers ? optionId(listId, completion.active) : undefined}
          onChange={(e) => {
            setCaret(e.target.selectionStart)
            outbox.write(e.target.value)
          }}
          onSelect={(e) => setCaret(e.currentTarget.selectionStart)}
          onKeyDown={onKeyDown}
          onPaste={onPaste}
          className={cn('block max-h-[clamp(2.75rem,min(0.4*var(--chat-height),var(--chat-height)-10rem),10.5rem)] w-full resize-none bg-transparent px-2.5 py-2.5 text-base leading-normal outline-none placeholder:text-muted-foreground md:pointer-fine:py-1.5 [@media_(max-height:240px)_and_(pointer:fine)]:py-0.5', shell && 'font-mono')}
        />
        <div className="[@container_(max-height:180px)]:flex [@container_(max-height:180px)]:items-center">
          {(box.photos.length > 0 || box.uploading > 0) && (
            <ul aria-label="Photos to send" className="flex min-w-0 gap-3 overflow-x-auto px-2 pb-1 pt-2 [@container_(max-height:180px)]:flex-1">
              {box.photos.map((name) => (
                <DraftPhoto key={name} sessionId={sessionId} name={name} onRemove={() => outbox.removePhoto(name)} />
              ))}
              {box.uploading > 0 && (
                <li role="status" className="grid h-10 w-16 shrink-0 place-items-center rounded-md border border-border bg-muted text-xs text-muted-foreground">Adding…</li>
              )}
            </ul>
          )}
          <div className="flex min-w-0 grow flex-wrap items-center gap-1.5 [@container_(max-height:180px)]:shrink-0">
            {!narrow && photoButton}
            <input
              ref={files}
              type="file"
              accept="image/*"
              multiple
              hidden
              aria-label="Photos"
              onChange={(e) => {
                void outbox.addPhotos(Array.from(e.target.files ?? []))
                e.target.value = '' // the same photo can be chosen again
              }}
            />
            {menu({ write: writeCommand, focus: () => input.current?.focus(), addPhoto: narrow && !fullOfPhotos ? () => files.current?.click() : undefined })}
            {tools}
            <div className="ml-auto flex shrink-0 items-center gap-1.5">
              {meter?.(narrow && box.editing ? 'ring-when-low' : 'all')}
              {box.editing && (
                <Tip label="Cancel edit">
                  <Button variant="ghost" size="sm" aria-label="Cancel" className="min-tap-44 h-9 w-9 shrink-0 p-0" onMouseDown={(e) => e.preventDefault()} onClick={outbox.cancelEdit}>
                    <X className="h-4 w-4" />
                  </Button>
                </Tip>
              )}
              <Button
                size="sm"
                className="min-tap-44 h-9 shrink-0 px-4"
                disabled={!ready}
                // The keyboard of a phone stays open. The same on pointerdown would cost WebKit the click.
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => send()}
              >
                {shell ? 'Run' : 'Send'}
              </Button>
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}

/** The keyboard of a phone leaves a command as it is typed. */
const AS_TYPED = { autoCapitalize: 'off', autoCorrect: 'off', spellCheck: false }

/** All the buttons in the box would leave too little room for the text. */
const NARROW = '(max-width: 479px)'

function useNarrow(width: string): boolean {
  const query = () => window.matchMedia?.(width)
  return useSyncExternalStore(
    (changed) => {
      const q = query()
      q?.addEventListener?.('change', changed)
      return () => q?.removeEventListener?.('change', changed)
    },
    () => query()?.matches ?? false,
  )
}

/** Confirm says in the agent's own words what a command does, and sends it when the user is sure. */
function Confirm({ command, catalogue: { commands, load }, outbox }: { command: string; catalogue: Catalogue; outbox: Outbox }) {
  useEffect(load, [load])
  const name = command.split(/\s/)[0]
  const does = commands?.find((c) => c.name === name)?.description
  return (
    <>
      {does && <p className="w-full text-sm text-muted-foreground">{name}: {does}</p>}
      <Button variant="outline" size="sm" className="min-tap-44 shrink-0" onClick={() => void outbox.run(command, true)}>Run {name}</Button>
    </>
  )
}

function describe({ text, photos }: Outgoing): string {
  const pictures = photos.length === 0 ? '' : photos.length === 1 ? '1 photo' : `${photos.length} photos`
  return [text, pictures].filter(Boolean).join(' · ')
}

/** Running is a command that the conversation does not have yet. Stop is in the line above the box. */
function Running({ run }: { run: ShellRun }) {
  const now = useNow(true)
  return (
    <div role="status" aria-label="Your command runs" className="flex items-center gap-2.5 rounded-md border border-dashed border-input bg-card px-3 py-[7px] text-sm">
      <SquareTerminal aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
      <code dir="ltr" className="min-w-0 flex-1 truncate font-mono text-[13px]">{run.text}</code>
      <span aria-hidden="true" className="shrink-0 tabular-nums text-muted-foreground">Running {formatDuration(Math.max(1000, now - run.at))}</span>
    </div>
  )
}

const WAITS_FOR: Partial<Record<ChatRefusal, string>> = {
  draft: 'Runs when the message box in Terminal is empty. There is text in it.',
  'shell-mode': 'Runs when the message box in Terminal is empty. There is a command in it.',
  question: 'Runs when the agent has your answer and is done.',
  'shell-menu': 'Runs when the message box is on the agent’s screen again. A menu is open there, or the terminal is too low.',
  subagent: 'Runs when Terminal shows the main agent again.',
  'side-pane': 'Runs when Terminal has left the pane beside the conversation.',
}

/** Waiting is a command that the daemon keeps until the agent is free. */
function Waiting({ line, outbox }: { line: WaitingLine; outbox: Outbox }) {
  const [asked, setAsked] = useState(false)
  const cancel = async () => {
    setAsked(true)
    await outbox.cancelLine(line)
    setAsked(false)
  }
  return (
    <div role="status" aria-label="Your command waits" className="flex items-center gap-2.5 rounded-md border border-dashed border-input bg-card py-1 pl-3 pr-1 text-sm">
      <SquareTerminal aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
      <div className="min-w-0 flex-1">
        <code dir="ltr" className="block truncate font-mono text-[13px]">{line.text}</code>
        <p className="text-xs text-muted-foreground">Waiting. {(line.why && WAITS_FOR[line.why]) ?? 'Runs when the agent is done.'}</p>
      </div>
      <Button variant="ghost" size="sm" className="min-tap-44 shrink-0" aria-label="Cancel this command" disabled={asked} onClick={() => void cancel()}>
        Cancel
      </Button>
    </div>
  )
}

/** Unsure says that nobody knows whether a message arrived. Only the user can tell. */
function Unsure({ outgoing, outbox, onTerminal }: { outgoing: Outgoing; outbox: Outbox; onTerminal: () => void }) {
  return (
    <section aria-label={outgoing.shell ? 'A command may not have run' : 'A message may not have arrived'} data-waits className="overflow-hidden rounded-lg border border-warning-border bg-card">
      <h2 className="flex items-center gap-2.5 bg-warning-soft px-4 py-2 text-sm font-semibold text-warning-foreground">
        <TriangleAlert className="h-4 w-4 shrink-0" />
        {outgoing.shell ? 'It is not known whether this command ran' : 'This message may not have arrived'}
      </h2>
      <p className="line-clamp-3 whitespace-pre-wrap break-words px-4 pt-3 text-sm">{describe(outgoing)}</p>
      <p className="px-4 pt-1 text-sm text-muted-foreground">{outgoing.shell ? 'SessionBay does not run it again. Look in Terminal what came of it.' : 'Look in Terminal before you send it again.'}</p>
      <div className="flex flex-wrap gap-2 px-4 pb-3 pt-2.5">
        <Button size="sm" className="min-tap-44" onClick={onTerminal}>Open Terminal</Button>
        {!outgoing.shell && <Button size="sm" variant="outline" className="min-tap-44" onClick={outbox.edit}>Edit</Button>}
        <Button size="sm" variant="ghost" className="min-tap-44" onClick={outbox.forget}>{outgoing.shell ? 'Close' : 'It arrived'}</Button>
      </div>
    </section>
  )
}

function DraftPhoto({ sessionId, name, onRemove }: { sessionId: string; name: string; onRemove: () => void }) {
  const [url, setUrl] = useState('')
  useEffect(() => {
    let closed = false
    let made = ''
    getUploadedChatPhoto(sessionId, name).then(
      (photo) => {
        if (closed) return
        made = URL.createObjectURL(photo)
        setUrl(made)
      },
      () => {}, // sending says when it is gone
    )
    return () => {
      closed = true
      if (made) URL.revokeObjectURL(made)
    }
  }, [sessionId, name])
  return (
    <li className="relative shrink-0">
      {url ? (
        <PhotoLink url={url}>
          <img src={url} alt="Photo to send" className="h-10 w-auto max-w-24 rounded-md border border-border object-cover" />
        </PhotoLink>
      ) : (
        <span className="grid h-10 w-16 place-items-center rounded-md border border-border bg-muted text-xs text-muted-foreground">Photo</span>
      )}
      <Tip label="Remove the photo">
        <button
          type="button"
          aria-label="Remove the photo"
          onClick={onRemove}
          className="absolute -right-2 -top-2 grid h-5 w-5 place-items-center rounded-full bg-foreground text-background after:absolute after:-inset-3 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <X className="h-3 w-3" />
        </button>
      </Tip>
    </li>
  )
}
