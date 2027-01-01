import { useEffect, useId, useState } from 'react'
import { Input } from '@/components/ui/input'
import { Segmented } from '@/components/ui/segmented'
import { runsInstalled } from '@/lib/installHelp'
import { printChord, sayChord } from '@/lib/keys/chord'
import { FIXED, GROUPS, SHORTCUTS, type KeyCommand, type Shortcut } from '@/lib/keys/registry'
import { chordIn, keysOf, type Changed, type Keyboard } from '@/lib/keys/rules'
import { thisKeyboard, useChanged } from '@/lib/keys/store'
import { changeKeys, loadKeys, useKeyProblem } from '@/lib/keys/sync'
import { KeyRow } from './KeyRow'
import { ResetAllKeys } from './ResetAllKeys'

const KEYBOARDS = [{ value: 'mac', label: 'Mac' }, { value: 'other', label: 'Windows and Linux' }]

const normal = (text: string) => text.toLowerCase().replaceAll('cmd', 'command').replace(/\s*\+\s*/g, '+').trim()

/** Whether a command is meant by what was typed: words of its name, or its keys as they are written or said. */
function isFound(shortcut: Shortcut, changed: Changed, keyboard: Keyboard, typed: string): boolean {
  const wanted = normal(typed)
  if (shortcut.title.toLowerCase().includes(typed.trim().toLowerCase())) return true
  return keysOf(shortcut.id, changed, keyboard).some((key) => [printChord, sayChord].some((write) => normal(write(chordIn(key), keyboard === 'mac')).includes(wanted)))
}

/** The keys of every command. They count at once, in every window: no part of the form, nothing to save. */
export function KeyboardSettings() {
  const id = useId()
  const mine = thisKeyboard()
  const [keyboard, setKeyboard] = useState<Keyboard>(mine)
  const [typed, setTyped] = useState('')
  const [recording, setRecording] = useState<KeyCommand | null>(null)
  const [said, setSaid] = useState('')
  const changed = useChanged()[keyboard]
  const problem = useKeyProblem()
  const installed = runsInstalled()
  // They may have been changed in another browser.
  useEffect(() => void loadKeys(), [])

  const found = SHORTCUTS.filter((one) => isFound(one, changed, keyboard, typed))
  const show = (next: Keyboard) => {
    setRecording(null)
    setKeyboard(next)
  }
  const reset = () => {
    void changeKeys(keyboard, null)
    setSaid('All commands have their first keys again.')
  }
  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center gap-3">
        <Input type="search" aria-label="Filter the shortcuts" placeholder="Filter by name or keys" value={typed} onChange={(event) => setTyped(event.target.value)} className="w-auto min-w-48 flex-1" />
        <div className="w-full sm:w-80">
          <Segmented aria-label="Keyboard" options={KEYBOARDS} value={keyboard} onChange={(next) => show(next as Keyboard)} />
        </div>
        {Object.keys(changed).length > 0 && <ResetAllKeys keyboard={keyboard} onReset={reset} />}
      </div>
      <div className="space-y-1 px-1.5 text-sm text-muted-foreground">
        <p>
          Changes count at once, in every window. VS Code keeps most keys for itself: there, only those with{' '}
          {keyboard === 'mac' ? 'Option and without Command' : 'Alt and without Ctrl'} work, and no arrows.
        </p>
        {keyboard === 'mac' && !installed && <p>In a tab, the keys marked “app” stay with the browser. The installed app gets those as well.</p>}
        {keyboard !== mine && <p>To add keys here, open this page on a computer with that keyboard.</p>}
      </div>
      {problem && (
        <p role="alert" className="break-words px-1.5 text-sm text-destructive-text">
          {problem}
        </p>
      )}
      <p role="status" className="sr-only">
        {said}
      </p>
      {found.length === 0 && <p className="py-6 text-center text-sm text-muted-foreground">No command has that name or those keys.</p>}
      {GROUPS.map((group) => {
        const rows = found.filter((one) => one.group === group)
        if (rows.length === 0) return null
        const heading = `${id}-${group.replaceAll(' ', '-')}`
        return (
          <section key={group} aria-labelledby={heading}>
            <h3 id={heading} className="mb-2 px-1.5 text-sm font-semibold">
              {group}
            </h3>
            <ul className="glass divide-y divide-border rounded-[1.375rem] px-4">
              {rows.map((one) => (
                <KeyRow
                  key={`${keyboard} ${one.id}`}
                  shortcut={one}
                  keyboard={keyboard}
                  changed={changed}
                  installed={installed}
                  canAdd={keyboard === mine}
                  isRecording={recording === one.id}
                  onRecord={(on) => setRecording(on ? one.id : null)}
                  say={setSaid}
                />
              ))}
            </ul>
          </section>
        )
      })}
      {!typed && (
        <section aria-labelledby={`${id}-fixed`} className="px-1.5 text-sm text-muted-foreground">
          <h3 id={`${id}-fixed`} className="mb-1 font-semibold text-foreground">
            Always the same
          </h3>
          <p>{FIXED.map((one) => `${one.title} ${printChord(one[keyboard][0], keyboard === 'mac')}`).join(', ')}.</p>
          <p>Arrows, Enter, Escape and Tab in lists, menus and text, and the numbers and letters in the questions of an agent.</p>
        </section>
      )}
    </div>
  )
}
