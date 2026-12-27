import { useCallback, useEffect, useState } from 'react'
import { opensPalette } from '@/lib/shortcut'

/** usePaletteKey holds whether the command palette is open, and opens it by its keys on every page.
 *  It hears them before the page does: a terminal and an editor would take them. */
export function usePaletteKey() {
  const [isOpen, setOpen] = useState(false)
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      const at = event.target instanceof Element ? event.target : null
      if (!opensPalette(event, Boolean(at?.closest('[data-terminal]')))) return
      // Another dialog that is open keeps the page until the user is done with it.
      if (document.querySelector('[role="dialog"]:not([data-palette])')) return
      event.preventDefault()
      event.stopPropagation()
      if (!event.repeat) setOpen((was) => !was)
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [])
  return { isOpen, open: useCallback(() => setOpen(true), []), close: useCallback(() => setOpen(false), []) }
}
