/** The time since a timestamp as "5m", in days from two days on. */
export function formatElapsed(iso: string): string {
  const ms = Date.now() - new Date(iso).getTime()
  if (Number.isNaN(ms)) return iso
  const seconds = Math.max(0, Math.floor(ms / 1000))
  if (seconds < 60) return `${seconds}s`
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes}m`
  const hours = Math.floor(minutes / 60)
  if (hours < 48) return `${hours}h`
  return `${Math.floor(hours / 24)}d`
}

/** "5m ago" for a timestamp. */
export function formatRelative(iso: string): string {
  return Number.isNaN(Date.parse(iso)) ? iso : `${formatElapsed(iso)} ago`
}

/** The time of day, and the date too when it was not today. */
export function clockOrDate(iso: string, now = new Date()): string {
  const at = new Date(iso)
  if (Number.isNaN(at.getTime())) return iso
  const isToday = at.toDateString() === now.toDateString()
  return at.toLocaleString(undefined, { ...(!isToday && { day: 'numeric', month: 'short' }), hour: '2-digit', minute: '2-digit' })
}

/** A timestamp in the user's own date and time format, "" for none. */
export function formatTime(iso: string): string {
  if (!iso) return ''
  return Number.isNaN(Date.parse(iso)) ? iso : new Date(iso).toLocaleString()
}
