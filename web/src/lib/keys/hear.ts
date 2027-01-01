import { useEffect, useRef } from 'react'
import { isMac } from '@/lib/platform'
import { chordOf, partsOf } from './chord'
import { shortcutOf, type KeyCommand, type Place } from './registry'
import { leftByEditor } from './rules'
import { hasKey } from './store'

// The one place where a page hears its shortcuts, before anything on the page takes the keys.

export interface Hearing {
  command: KeyCommand
  act: () => void
  /** It would change nothing now, and the key is the page's or the browser's. */
  isIdle?: () => boolean
  /** It acts again and again while the keys are held. */
  repeats?: boolean
  /** Only for keys that are pressed there. */
  at?: (target: Element | null, chord: string) => boolean
  /** A dialog that does not keep the key from the command, as a selector. */
  over?: string
}

const DIALOGS = ['[role="dialog"]', '[role="alertdialog"]']
const RANK: Record<Place, number> = { tab: 0, chat: 0, terminal: 1, window: 2 }
// The keys that enlarge a pane fill the screen where there is only one.
const rankOf = ({ command }: Hearing) => (command === 'full screen' ? 3 : RANK[shortcutOf(command).place])

let hearings: readonly Hearing[] = []
let isPaused = false

/** Has no shortcut act while the user presses the keys for one. */
export function pauseShortcuts(): () => void {
  isPaused = true
  return () => {
    isPaused = false
  }
}

const isBehindDialog = ({ over }: Hearing) => document.querySelector(DIALOGS.map((one) => one + (over ? `:not(${over})` : '')).join(', ')) !== null

function handle(event: KeyboardEvent, chord: string, meant: readonly Hearing[]) {
  const [first] = meant.filter((one) => !one.isIdle?.()).sort((a, b) => rankOf(a) - rankOf(b))
  if (!first) return
  if (isBehindDialog(first)) {
    // The browser would close the window, or open a tab, behind a question that is not answered.
    if (isMac() && partsOf(chord).modifiers.includes('Mod') && shortcutOf(first.command).group === 'Tabs and panes') event.preventDefault()
    return
  }
  event.preventDefault()
  event.stopPropagation()
  if (!event.repeat || first.repeats) first.act()
}

function onKey(event: KeyboardEvent) {
  if (isPaused || event.isComposing || event.keyCode === 229) return
  const chord = chordOf(event, isMac())
  if (!chord) return
  const target = event.target instanceof Element ? event.target : null
  const inTerminal = Boolean(target?.closest('[data-terminal]'))
  handle(event, chord, hearings.filter((one) => hasKey(one.command, chord, inTerminal) && (one.at?.(target, chord) ?? true)))
}

/** Has commands act on their keys, until what it returns is called. */
export function hearShortcuts(more: readonly Hearing[]): () => void {
  if (hearings.length === 0) window.addEventListener('keydown', onKey, true)
  hearings = [...hearings, ...more]
  return () => {
    hearings = hearings.filter((one) => !more.includes(one))
    if (hearings.length === 0) window.removeEventListener('keydown', onKey, true)
  }
}

/** The same in the frame of VS Code, for the commands of tabs and panes that this page hears. */
export function hearInEditor(editor: Window) {
  const heard = () => hearings.filter(({ command }) => shortcutOf(command).group === 'Tabs and panes')
  editor.addEventListener('keydown', (event) => {
    const chord = chordOf(event, isMac())
    if (isPaused || !chord || !leftByEditor(chord)) return
    handle(event, chord, heard().filter(({ command }) => hasKey(command, chord, false)))
  }, true)
  // VS Code closes a file with these keys. Those that it leaves would close the window with all its panes.
  editor.addEventListener('keydown', (event) => {
    if (chordOf(event, isMac()) !== 'Mod+KeyW') return
    if (heard().some(({ command, isIdle }) => command === 'close' && !isIdle?.())) event.preventDefault()
  })
}

/** Hears one command for as long as a component is there, with what it does at the time. */
export function useShortcut(hearing: Hearing) {
  const latest = useRef(hearing)
  latest.current = hearing
  const { command, over } = hearing
  useEffect(
    () =>
      hearShortcuts([{
        command, over,
        act: () => latest.current.act(),
        isIdle: () => latest.current.isIdle?.() ?? false,
        at: (target, chord) => latest.current.at?.(target, chord) ?? true,
      }]),
    [command, over],
  )
}
