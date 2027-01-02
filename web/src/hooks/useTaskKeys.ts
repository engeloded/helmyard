import { useEffect, useRef } from 'react'

export interface TaskKeys {
  move: (step: 1 | -1) => void
  select: () => void
  open: () => void
  back: () => void
  filter: () => void
  choose: () => void
  /** Folds the branch of the tree that has the focus, or opens it. */
  fold: (isFolded: boolean) => void
  create: () => void
  status: () => void
  edit: () => void
  help: () => void
}

const LAYER = '[role="dialog"],[role="alertdialog"],[role="menu"],[role="listbox"]'
const FIELD = 'input:not([type="checkbox"],[type="radio"]),textarea,select,[contenteditable="true"]'

/** The keys of the Tasks page. None works while a field has the focus or something lies on top, nor
 *  while the page *rests*. */
export function useTaskKeys(keys: TaskKeys, rests: boolean) {
  const latest = useRef({ keys, rests })
  latest.current = { keys, rests }
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (latest.current.rests || event.defaultPrevented || event.ctrlKey || event.metaKey || event.altKey) return
      const target = event.target as HTMLElement | null
      if (target?.closest?.(FIELD) || document.querySelector(LAYER)) return
      const { move, select, open, back, filter, choose, fold, create, status, edit, help } = latest.current.keys
      // Inside the open ticket the arrows scroll, and Enter is for what has the focus.
      const inPanel = Boolean(target?.closest?.('[data-task-panel]'))
      // Among choices the arrows go from one to the next.
      const inChoice = Boolean(target?.closest?.('[role="radiogroup"]'))
      const free = !target || target === document.body || target.id === 'main-content'
      const act: Record<string, (() => void) | false> = {
        j: () => move(1),
        k: () => move(-1),
        ArrowDown: !inPanel && !inChoice && (() => move(1)),
        ArrowUp: !inPanel && !inChoice && (() => move(-1)),
        ArrowLeft: !inPanel && !inChoice && (() => fold(true)),
        ArrowRight: !inPanel && !inChoice && (() => fold(false)),
        Enter: free && open,
        Escape: back,
        x: select, '/': filter, f: choose, c: create, s: status, e: edit, '?': help,
      }
      const run = Object.hasOwn(act, event.key) && act[event.key]
      if (!run) return
      event.preventDefault()
      run()
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [])
}
