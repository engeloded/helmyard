import { useRef, useState, type FocusEvent, type KeyboardEvent, type RefObject } from 'react'
import { focusSession } from '@/lib/focusSession'
import { useKeptFocus } from './useKeptFocus'
import { itemsOf } from './useStill'

/** Letters that follow each other this fast are one word. */
const WORD_MS = 700

/** useListKeys makes a list one stop of the Tab key: the arrows go through its items, letters go to a
 *  name, and Escape returns to the session. `keys` are the items that show, and `first` is where Tab
 *  comes in. */
export function useListKeys(list: RefObject<HTMLElement | null>, keys: string[], first?: string) {
  const [at, setAt] = useState<string>()
  const kept = useKeptFocus(list)
  const typed = useRef({ word: '', when: 0 })
  const stop = [at, first].find((key) => key !== undefined && keys.includes(key)) ?? keys[0]

  const toName = (letter: string, items: HTMLElement[], from: number) => {
    const now = Date.now()
    const word = (now - typed.current.when < WORD_MS ? typed.current.word : '') + letter.toLowerCase()
    typed.current = { word, when: now }
    // The next one of that letter, or the same one while the word goes on.
    const start = word.length > 1 ? from : from + 1
    const turned = [...items.slice(start), ...items.slice(0, start)]
    return turned.find((item) => item.dataset.name?.toLowerCase().startsWith(word))
  }

  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (event.ctrlKey || event.metaKey || event.altKey) return
    // A menu of a row is drawn elsewhere, but its keys come by here.
    if (!(event.target instanceof HTMLElement) || !event.currentTarget.contains(event.target)) return
    // A tip that shows takes Escape for itself, and may have it: the way back takes one press all the same.
    if (event.key === 'Escape') {
      event.preventDefault()
      return focusSession()
    }
    if (event.defaultPrevented) return
    const items = itemsOf(list.current)
    const row = event.target.closest('[data-row]')
    const from = items.findIndex((item) => item === event.target || item === row?.querySelector('[data-item]'))
    if (from < 0) return
    const menu = row?.querySelector<HTMLElement>('[data-row-menu]')
    // The chevron of a row stands left of it, and its menu right.
    const chevron = row?.querySelector<HTMLElement>('[data-row-fold]')
    const isOnRow = event.target === items[from]
    const next: Record<string, HTMLElement | null | undefined> = {
      ArrowDown: items[from + 1], ArrowUp: items[from - 1], Home: items[0], End: items.at(-1),
      ArrowRight: event.target === chevron ? items[from] : menu, ArrowLeft: isOnRow ? (chevron ?? items[from]) : items[from],
    }
    const isKey = Object.hasOwn(next, event.key)
    // A space belongs to the word that is being typed. Without one it is the key of the page or the button.
    const isTyping = typed.current.word !== '' && Date.now() - typed.current.when < WORD_MS
    const isLetter = event.key.length === 1 && (event.key !== ' ' || isTyping)
    if (isKey) typed.current = { word: '', when: 0 }
    if (!isKey && !isLetter) return
    event.preventDefault()
    const to = isKey ? next[event.key] : toName(event.key, items, from)
    to?.focus()
  }

  return {
    tabIndexOf: (key: string) => (key === stop ? 0 : -1),
    keys: {
      onKeyDown,
      onFocus: (event: FocusEvent<HTMLElement>) => {
        const item = (event.target as HTMLElement).closest<HTMLElement>('[data-item]')
        if (item) setAt(item.dataset.item)
        kept.onFocus(event)
      },
      onBlur: (event: FocusEvent<HTMLElement>) => {
        if (!event.currentTarget.contains(event.relatedTarget)) setAt(undefined)
        kept.onBlur(event)
      },
    },
  }
}
