import { focusSession } from '@/lib/focusSession'
import { useShortcut } from '@/lib/keys/hear'

/** F6 in the page of the built-in Browser leads to its address bar: that is the screen's own. */
export const leftToBrowser = (target: Element | null, chord: string) => chord !== 'F6' || !target?.closest('[data-browser-input]')

/** Goes from the page to the list of sessions and back by its key, as between the parts of a window. */
export function useSidebarKey() {
  useShortcut({
    command: 'sidebar',
    at: leftToBrowser,
    act: () => {
      const sidebar = document.querySelector('[data-sidebar]')
      if (sidebar?.contains(document.activeElement)) return focusSession()
      const to = sidebar?.querySelector<HTMLElement>('[data-session-list] [data-item][tabindex="0"]') ?? sidebar?.querySelector<HTMLElement>('button')
      to?.focus()
    },
  })
}
