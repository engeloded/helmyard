import { useEffect, useRef } from 'react'

export interface TaskKeys {
  move: (step: 1 | -1) => void
  select: () => void
  open: () => void
  back: () => void
  filter: () => void
  create: () => void
  status: () => void
  edit: () => void
  help: () => void
}

const LAYER = '[role="dialog"],[role="alertdialog"],[role="menu"],[role="listbox"]'
const FIELD = 'input:not([type="checkbox"]),textarea,select,[contenteditable="true"]'

/** The keys of the Tasks page. None works while a field has the focus or something lies on top. */
export function useTaskKeys(keys: TaskKeys) {
  const latest = useRef(keys)
  latest.current = keys
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.ctrlKey || event.metaKey || event.altKey) return
      const target = event.target as HTMLElement | null
      if (target?.closest?.(FIELD) || document.querySelector(LAYER)) return
      const { move, select, open, back, filter, create, status, edit, help } = latest.current
      // Inside the open ticket the arrows scroll, and Enter is for what has the focus.
      const inPanel = Boolean(target?.closest?.('[data-task-panel]'))
      const free = !target || target === document.body || target.id === 'main-content'
      const act: Record<string, (() => void) | false> = {
        j: () => move(1),
        k: () => move(-1),
        ArrowDown: !inPanel && (() => move(1)),
        ArrowUp: !inPanel && (() => move(-1)),
        Enter: free && open,
        Escape: back,
        x: select, '/': filter, c: create, s: status, e: edit, '?': help,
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
