const LINES = [...'123456789'].map((n) => `[data-asks] [data-key="${n}"]`).join()

/** isKeyInSight says whether the user can see what a key of the keyboard would do on the card that
 *  asks something: its line or button (data-key), else the line that has the cursor
 *  (data-current), else Cancel; and with it all of the numbered lines, where there is room for
 *  them. Nobody means what they have scrolled away from. */
export function isKeyInSight(key: string): boolean {
  const find = (is: string) => document.querySelector(`[data-asks] ${is}`)
  const target = find(`[data-key="${key}"]`) ?? find('[data-current]') ?? find('[data-key="Escape"]')
  const list = target?.closest('[role="log"]')
  // The conversation of a subagent can lie over it.
  if (!target || !list || target.closest('[inert]')) return false
  const room = list.getBoundingClientRect()
  // The user's pinned message lies over the top of the list. Browsers round.
  const pin = parseFloat(getComputedStyle(target).getPropertyValue('--chat-pin')) || 0
  const from = room.top + Math.min(pin, room.height) - 1
  const to = room.bottom + 1
  const { top, bottom } = target.getBoundingClientRect()
  const lines = Array.from(document.querySelectorAll(LINES), (line) => line.getBoundingClientRect())
  const first = Math.min(top, ...lines.map((line) => line.top))
  const last = Math.max(bottom, ...lines.map((line) => line.bottom))
  return last - first <= to - from ? first >= from && last <= to : top >= from && bottom <= to
}
