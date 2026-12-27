import { useEffect } from 'react'
import { focusSession } from '@/lib/focusSession'

/** F6 goes from the page to the list of sessions and back, as between the parts of a window. In a
 *  terminal the key belongs to the program that runs there. */
export function useSidebarKey() {
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'F6' || event.ctrlKey || event.metaKey || event.altKey || event.shiftKey) return
      const at = event.target instanceof Element ? event.target : null
      if (at?.closest('[data-terminal]') || document.querySelector('[role="dialog"], [role="alertdialog"]')) return
      event.preventDefault()
      const sidebar = document.querySelector('[data-sidebar]')
      if (at && sidebar?.contains(at)) return focusSession()
      const to = sidebar?.querySelector<HTMLElement>('[data-session-list] [data-item][tabindex="0"]') ?? sidebar?.querySelector<HTMLElement>('button')
      to?.focus()
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [])
}
