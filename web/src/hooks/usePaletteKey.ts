import { useCallback, useState } from 'react'
import { useShortcut } from '@/lib/keys/hear'

/** usePaletteKey holds whether the command palette is open, and opens it by its keys on every page. */
export function usePaletteKey() {
  const [isOpen, setOpen] = useState(false)
  // Another dialog that is open keeps the page until the user is done with it.
  useShortcut({ command: 'palette', act: () => setOpen((was) => !was), over: '[data-palette]' })
  return { isOpen, open: useCallback(() => setOpen(true), []), close: useCallback(() => setOpen(false), []) }
}
