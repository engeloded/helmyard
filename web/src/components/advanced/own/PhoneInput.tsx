// The input under the own view on a touch screen: a message box with one round button, and one
// row of the keys that a phone lacks. All of it stands around the terminal, never on its text,
// and nothing that opens changes its height, which would resize the agent.

import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { ArrowDown, ArrowUp, CornerDownLeft, Ellipsis, ImagePlus, Square } from 'lucide-react'
import { HARNESS_KEYS } from '@/lib/harnessKeys'
import { cn } from '@/lib/utils'
import { changeDraft, getDraft, lineArrived, lineLost, lineSent, newLineId, subscribeToDrafts } from '../commandDraft'
import { ENTER, ESC, SPECIAL_KEYS, TAB, resolveKeyBytes } from '../terminalKeys'
import type { SendLine } from '../useTerminalConnection'
import type { Reading } from './newLines'
import { PhoneKey } from './PhoneKey'
import { Tip } from '@/components/ui/tip'
import { SHIFT_TAB, findInsertedChar } from './phoneKeys'
import type { ModifierName, PhoneKeys, TerminalAgent } from './usePhoneKeys'

/** A second tap on the round button this soon after a message would be an Enter nobody meant. */
export const AFTER_SEND_MS = 500
/** Two Escapes in one read would be one key to some programs. */
export const ESC_APART_MS = 80

const special = (id: string) => SPECIAL_KEYS.find((key) => key.id === id)!

const KEY = 'flex h-11 min-w-0 select-none items-center justify-center rounded-[11px] border border-border bg-card font-mono text-sm text-foreground touch-manipulation [-webkit-touch-callout:none] active:bg-primary active:text-primary-foreground aria-pressed:border-transparent aria-pressed:bg-primary aria-pressed:text-primary-foreground'
const ROUND = 'flex h-11 w-11 shrink-0 select-none items-center justify-center rounded-full touch-manipulation disabled:opacity-40'

export interface PhoneInputProps {
  keys: PhoneKeys
  agent: TerminalAgent
  /** Names the terminal that an unsent message belongs to. */
  draftKey: string
  send: SendLine
  /** A message that may have arrived is back in the box. */
  onReturned: () => void
  onPhotos: (photos: File[]) => void
  onZoom: (delta: number) => void
  cursorKeyMode: () => boolean
  reading: Reading
  onEnd: () => void
  /** The page's own controls, where its header is out of view. */
  pageBack?: ReactNode
  pageControl?: ReactNode
}

export function PhoneInput({ keys, agent, draftKey, send, onReturned, onPhotos, onZoom, cursorKeyMode, reading, onEnd, pageBack, pageControl }: PhoneInputProps) {
  const { text, returned } = useSyncExternalStore(subscribeToDrafts, () => getDraft(draftKey))
  const setText = (next: string) => changeDraft(draftKey, (draft) => ({ ...draft, text: next }))
  useEffect(() => {
    if (!returned) return
    onReturned()
    changeDraft(draftKey, (draft) => ({ ...draft, returned: false }))
  }, [returned, draftKey, onReturned])

  const [isMore, setIsMore] = useState(false)
  // A new box for each message: a keyboard that still composes would put the sent word back.
  const [generation, setGeneration] = useState(0)
  const generationRef = useRef(0)
  const refocus = useRef(false)
  // A new box puts its caret at the start, not where the old one had it.
  const caret = useRef(0)
  const box = useRef<HTMLTextAreaElement>(null)
  const sentAt = useRef(-Infinity)
  const second = useRef<number | undefined>(undefined)
  useEffect(() => () => window.clearTimeout(second.current), [])

  const renewBox = (at = 0) => {
    caret.current = at
    refocus.current = document.activeElement === box.current
    generationRef.current += 1
    setGeneration(generationRef.current)
  }

  useLayoutEffect(() => {
    if (refocus.current) {
      box.current?.focus()
      box.current?.setSelectionRange(caret.current, caret.current)
    }
    refocus.current = false
  }, [generation])

  // As high as its text, up to what the style allows.
  useLayoutEffect(() => {
    const element = box.current
    if (!element) return
    element.style.height = 'auto'
    if (element.scrollHeight) element.style.height = `${element.scrollHeight}px`
  }, [text, generation])

  const change = (value: string, from: number) => {
    if (from !== generationRef.current) return
    if (keys.isHeld()) {
      // The key comes from the phone's keyboard, which may compose it: it counts at once.
      const inserted = findInsertedChar(text, value)
      if (inserted !== null) {
        // Where the caret was before the keyboard put the character in.
        const end = box.current?.selectionEnd ?? value.length
        keys.key(inserted)
        renewBox(Math.max(0, end - inserted.length))
        return
      }
      keys.clear()
    }
    setText(value)
  }

  const isTyped = text !== ''
  const action = isTyped ? 'send' : agent.working ? 'stop' : 'enter'
  const actionName = action === 'send' ? 'Send' : action === 'stop' ? 'Stop' : 'Enter'

  const round = () => {
    setIsMore(false)
    // What is in the box now, with a word that the keyboard still composes.
    const line = box.current?.value ?? text
    if (!line) {
      if (Date.now() - sentAt.current < AFTER_SEND_MS) return
      if (agent.working) keys.key(ESC, { ctrl: false, alt: false })
      else keys.key(ENTER)
      return
    }
    const id = newLineId()
    const isSent = send(line, {
      onArrived: () => changeDraft(draftKey, (draft) => lineArrived(draft, id)),
      onLost: () => changeDraft(draftKey, (draft) => lineLost(draft, id)),
    })
    if (!isSent) return
    sentAt.current = Date.now()
    keys.clear()
    changeDraft(draftKey, (draft) => lineSent(draft, id, line))
    renewBox()
  }

  const arrow = (id: string) => () => keys.key(resolveKeyBytes(special(id), cursorKeyMode()))
  const modifier = (name: ModifierName) => ({
    onDown: () => keys.press(name),
    onUp: () => keys.release(name),
    // Its key comes from the keyboard, so the box is to be free for it.
    onTapped: name === 'alt' ? () => setIsMore(false) : undefined,
    onCancel: () => keys.cancel(name),
    'aria-pressed': name === 'ctrl' ? keys.isCtrl : keys.isAlt,
  })
  const locked = (name: ModifierName) => keys.mods[name].arm === 'locked' && 'underline decoration-2 underline-offset-4'
  const held = [keys.isCtrl && 'Ctrl', keys.isAlt && 'Alt'].filter(Boolean).join(' + ')

  const escTwice = () => {
    keys.key(ESC)
    window.clearTimeout(second.current)
    second.current = window.setTimeout(() => keys.key(ESC), ESC_APART_MS)
  }

  return (
    <div data-testid="phone-input" className="z-20 flex shrink-0 flex-col gap-1.5 border-t border-border bg-background px-2 pt-2 pb-safe landscape:flex-row landscape:items-end">
      <div className="relative min-w-0 landscape:flex-1">
        <div className="flex flex-wrap items-end gap-x-1 rounded-[22px] border border-input bg-card p-1 focus-within:border-ring landscape:flex-nowrap">
          <textarea
            key={generation}
            ref={box}
            rows={1}
            value={text}
            onChange={(event) => change(event.target.value, generation)}
            // Not for a renewed box: Alt may be held in the keys behind ⋯, and is to stay.
            onFocus={() => {
              if (!refocus.current) setIsMore(false)
            }}
            placeholder={held ? `${held} + …` : agent.harness === 'shell' ? 'Type a command' : 'Message the agent'}
            aria-label="Message"
            autoCapitalize="off"
            autoCorrect="off"
            autoComplete="off"
            spellCheck={false}
            // iOS zooms the page into a box whose text is smaller than 16px.
            className="block max-h-[7.5rem] w-full resize-none bg-transparent px-3 py-2.5 text-base leading-6 text-foreground outline-none placeholder:text-muted-foreground landscape:order-2 landscape:max-h-[3rem] landscape:w-auto landscape:min-w-0 landscape:flex-1"
          />
          <div className="flex shrink-0 items-center landscape:order-1">
            {pageBack}
            <Photos onPhotos={onPhotos} />
          </div>
          <div className="flex h-11 min-w-0 flex-1 items-center gap-1 overflow-x-auto no-scrollbar landscape:order-3 landscape:max-w-[45%] landscape:flex-initial">
            {keys.isCtrl ? (
              HARNESS_KEYS[agent.harness].shortcuts.map(({ letter, name }) => (
                <PhoneKey key={letter} onPress={() => keys.key(letter.toLowerCase(), { ctrl: true })} aria-label={`Ctrl+${letter}${name && ` ${name}`}`} className={cn(KEY, 'h-9 shrink-0 gap-1.5 px-3')}>
                  <b>{letter}</b>
                  {name ? <span className="font-sans text-xs">{name}</span> : null}
                </PhoneKey>
              ))
            ) : reading.isUp ? (
              <button
                type="button"
                onMouseDown={(event) => event.preventDefault()}
                onClick={onEnd}
                className="mx-auto inline-flex h-9 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full bg-primary px-3 text-xs font-medium text-primary-foreground"
              >
                {reading.newLines > 0 ? `${reading.newLines.toLocaleString('en-US')} new ${reading.newLines === 1 ? 'line' : 'lines'}` : 'Latest'}
                <ArrowDown className="h-3.5 w-3.5" />
              </button>
            ) : null}
          </div>
          <div className="flex shrink-0 items-center gap-1 landscape:order-4">
            {keys.isCtrl ? null : pageControl}
            <Tip label={actionName}>
              <button
                type="button"
                aria-label={actionName}
                data-action={action}
                onMouseDown={(event) => event.preventDefault()}
                onClick={round}
                className={cn(ROUND, action === 'stop' ? 'bg-foreground text-background' : 'bg-primary text-primary-foreground')}
              >
                {action === 'send' ? <ArrowUp className="h-5 w-5" /> : action === 'stop' ? <Square className="h-4 w-4 fill-current" /> : <CornerDownLeft className="h-5 w-5" />}
              </button>
            </Tip>
          </div>
        </div>
        {isMore && (
          <div role="group" aria-label="More keys" className="absolute inset-0 grid grid-cols-6 content-center gap-1 rounded-[22px] border border-border bg-popover p-1 landscape:flex landscape:items-center landscape:overflow-x-auto landscape:[&>button]:min-w-11 landscape:[&>button]:shrink-0">
            <PhoneKey repeats onPress={arrow('arrow-left')} aria-label="Arrow left" className={KEY}>←</PhoneKey>
            <PhoneKey repeats onPress={arrow('arrow-right')} aria-label="Arrow right" className={KEY}>→</PhoneKey>
            <PhoneKey onPress={arrow('home')} aria-label="Home" className={cn(KEY, 'text-xs')}>Home</PhoneKey>
            <PhoneKey onPress={arrow('end')} aria-label="End" className={cn(KEY, 'text-xs')}>End</PhoneKey>
            <PhoneKey repeats onPress={arrow('page-up')} aria-label="Page up" className={cn(KEY, 'text-xs')}>PgUp</PhoneKey>
            <PhoneKey repeats onPress={arrow('page-down')} aria-label="Page down" className={cn(KEY, 'text-xs')}>PgDn</PhoneKey>
            <PhoneKey {...modifier('alt')} className={cn(KEY, locked('alt'))}>Alt</PhoneKey>
            <PhoneKey onPress={escTwice} aria-label="Escape twice" className={cn(KEY, 'col-span-3 whitespace-nowrap landscape:px-3')}>Esc Esc</PhoneKey>
            <PhoneKey onPress={() => onZoom(-1)} aria-label="Make terminal text smaller" className={KEY}>A−</PhoneKey>
            <PhoneKey onPress={() => onZoom(1)} aria-label="Make terminal text larger" className={KEY}>A+</PhoneKey>
          </div>
        )}
      </div>
      <div role="group" aria-label="Keys" className="grid shrink-0 grid-cols-7 gap-1 pb-1.5 landscape:w-[22rem]">
        <PhoneKey onPress={() => keys.key(ESC)} aria-label="Escape" className={KEY}>Esc</PhoneKey>
        <PhoneKey onPress={() => keys.key(SHIFT_TAB)} aria-label="Shift Tab" className={KEY}>⇧Tab</PhoneKey>
        <PhoneKey onPress={() => keys.key(TAB)} aria-label="Tab" className={KEY}>Tab</PhoneKey>
        <PhoneKey {...modifier('ctrl')} className={cn(KEY, locked('ctrl'))}>Ctrl</PhoneKey>
        <PhoneKey repeats onPress={arrow('arrow-up')} aria-label="Arrow up" className={KEY}>↑</PhoneKey>
        <PhoneKey repeats onPress={arrow('arrow-down')} aria-label="Arrow down" className={KEY}>↓</PhoneKey>
        <PhoneKey onPress={() => setIsMore((open) => !open)} aria-label="More keys" aria-expanded={isMore} className={cn(KEY, 'aria-expanded:bg-accent')}>
          <Ellipsis className="h-4 w-4" />
        </PhoneKey>
      </div>
    </div>
  )
}

/** Opens the phone's own choice of its photos and its camera. */
function Photos({ onPhotos }: { onPhotos: (photos: File[]) => void }) {
  const picker = useRef<HTMLInputElement>(null)
  return (
    <>
      <input
        ref={picker}
        type="file"
        accept="image/*"
        multiple
        hidden
        onChange={({ currentTarget }) => {
          const photos = Array.from(currentTarget.files ?? [])
          // Or choosing the same photo again would not be a change.
          currentTarget.value = ''
          if (photos.length > 0) onPhotos(photos)
        }}
      />
      <Tip label="Add a photo">
        <button type="button" aria-label="Add a photo" onMouseDown={(event) => event.preventDefault()} onClick={() => picker.current?.click()} className={cn(ROUND, 'text-muted-foreground')}>
          <ImagePlus className="h-5 w-5" />
        </button>
      </Tip>
    </>
  )
}
