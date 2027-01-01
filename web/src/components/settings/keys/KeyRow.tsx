import { useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { Plus, RotateCcw } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { printChord, printKeys, sayChord } from '@/lib/keys/chord'
import type { Key, Shortcut } from '@/lib/keys/registry'
import { addition, chordIn, keysOf, notesOn, readKey, refusalOf, titlesOf, usersOf, withoutChord, type Changed, type Keyboard } from '@/lib/keys/rules'
import { changeKeys } from '@/lib/keys/sync'
import { warningOf } from '@/lib/keys/taken'
import { KeyChip } from './KeyChip'
import { useRecorder } from './useRecorder'

const MOST_KEYS = 8

interface Props {
  shortcut: Shortcut
  keyboard: Keyboard
  changed: Changed
  installed: boolean
  /** Keys can be pressed only on the keyboard that is there. */
  canAdd: boolean
  isRecording: boolean
  onRecord: (on: boolean) => void
  /** Says something to a screen reader. */
  say: (words: string) => void
}

/** One command: what it does, its keys, and what gives it others. */
export function KeyRow({ shortcut, keyboard, changed, installed, canAdd, isRecording, onRecord, say }: Props) {
  const { id, title } = shortcut
  const mac = keyboard === 'mac'
  const keys = keysOf(id, changed, keyboard)
  const isChanged = changed[id] !== undefined
  const worksHere = (key: Key) => installed || readKey(key).when !== 'app'
  const row = useRef<HTMLLIElement>(null)
  const add = useRef<HTMLButtonElement>(null)
  /** Keys that were pressed and cannot be taken as they are. */
  const [asked, setAsked] = useState<{ chord: string; refusal: string | null } | null>(null)
  const clash = asked && !asked.refusal ? usersOf(asked.chord, id, changed, keyboard).same : []

  // The element that had the focus goes with what is pressed.
  const takeFocus = () => (add.current ?? row.current)?.focus()
  const end = () => {
    flushSync(() => {
      setAsked(null)
      onRecord(false)
    })
    takeFocus()
  }
  const take = (chord: string) => {
    void changeKeys(keyboard, addition(id, chord, changed, keyboard))
    say(`${sayChord(chord, mac)} is now a key of ${title}. ${warningOf(chord, keyboard) ?? ''}`)
    end()
  }
  const onChord = (chord: string) => {
    const refusal = refusalOf(chord, keyboard)
    const { same } = usersOf(chord, id, changed, keyboard)
    if (!refusal && same.length === 0) return take(chord)
    setAsked({ chord, refusal })
    say(`${sayChord(chord, mac)}. ${refusal ?? `Used by ${titlesOf(same)}.`}`)
  }
  const held = useRecorder(isRecording, { onChord, onCancel: end })
  const remove = (chord: string) => {
    void changeKeys(keyboard, { [id]: withoutChord(keys, chord) })
    say(`${sayChord(chord, mac)} removed from ${title}.`)
    takeFocus()
  }
  const reset = () => {
    void changeKeys(keyboard, { [id]: null })
    say(`${title} has its first keys again.`)
    takeFocus()
  }

  return (
    <li ref={row} tabIndex={-1} aria-label={title} className="space-y-2 py-3 outline-none">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <p className="min-w-[min(100%,12rem)] flex-1 text-sm font-medium">{title}</p>
        <div className="flex min-w-0 flex-wrap items-center gap-1.5 md:justify-end">
          {keys.length > 0 ? (
            <ul aria-label={`Keys of ${title}`} className="flex flex-wrap gap-1.5">
              {/* Those that work in this window come first. */}
              {[...keys].sort((a, b) => Number(!worksHere(a)) - Number(!worksHere(b))).map((key) => (
                <KeyChip key={key} value={key} keyboard={keyboard} works={worksHere(key)} title={title} onRemove={() => remove(chordIn(key))} />
              ))}
            </ul>
          ) : (
            <span className="text-sm text-muted-foreground">No keys</span>
          )}
          {canAdd && keys.length < MOST_KEYS && (
            <Tip label="Add keys">
              <Button ref={add} variant="ghost" size="sm" className="min-tap-44 h-8 w-8 p-0 text-muted-foreground" aria-label={`Add keys to ${title}`} aria-expanded={isRecording} onClick={() => (isRecording ? end() : onRecord(true))}>
                <Plus aria-hidden="true" className="h-4 w-4" />
              </Button>
            </Tip>
          )}
          {isChanged && (
            <Tip label="Back to the first keys">
              <Button variant="ghost" size="sm" className="min-tap-44 h-8 w-8 p-0 text-muted-foreground" aria-label={`Reset the keys of ${title}`} onClick={reset}>
                <RotateCcw aria-hidden="true" className="h-4 w-4" />
              </Button>
            </Tip>
          )}
        </div>
      </div>
      {isRecording && (
        <div role="group" aria-label={`New keys for ${title}`} className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border border-ring bg-background px-3 py-2 text-sm">
          <span className="min-w-[min(100%,12rem)] flex-1">
            {asked ? (
              <>
                <span className="font-medium">{printChord(asked.chord, mac)}</span> {asked.refusal ?? `is used by ${titlesOf(clash)}.`}
              </>
            ) : held.length > 0 ? (
              <span className="font-medium">{printKeys([...held, '…'], mac)}</span>
            ) : (
              'Press the keys. Escape cancels.'
            )}
          </span>
          {clash.length > 0 && asked && (
            <Button size="sm" className="min-tap-44" onClick={() => take(asked.chord)}>
              Move it here
            </Button>
          )}
          <Button size="sm" variant="ghost" className="min-tap-44" onClick={end}>
            Cancel
          </Button>
        </div>
      )}
      {notesOn(shortcut, changed, keyboard).map((note) => (
        <p key={note} className="text-xs text-warning-foreground">
          {note}
        </p>
      ))}
    </li>
  )
}
