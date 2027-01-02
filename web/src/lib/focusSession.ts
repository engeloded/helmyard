/** Gives the focus to what the page is there for: the terminal, the message box of Chat, or the page. */
export function focusSession() {
  const main = document.getElementById('main-content')
  const box = main?.querySelector<HTMLElement>('[data-terminal] textarea, [data-chat-box] textarea:not([disabled])')
  ;(box ?? main)?.focus()
}
