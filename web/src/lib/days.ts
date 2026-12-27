const DAY_MS = 86_400_000

const midnight = (date: Date) => new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime()

/** The day of a time as people say it: Today, Yesterday, a weekday within the last week, else a date. */
export function dayName(iso: string, now = new Date()): string {
  const at = new Date(iso)
  if (Number.isNaN(at.getTime())) return iso
  // Rounded, since a day can have 23 or 25 hours.
  const back = Math.round((midnight(now) - midnight(at)) / DAY_MS)
  if (back <= 0) return 'Today'
  if (back === 1) return 'Yesterday'
  if (back < 7) return at.toLocaleDateString(undefined, { weekday: 'long' })
  return at.toLocaleDateString(undefined, { day: 'numeric', month: 'long', ...(at.getFullYear() !== now.getFullYear() && { year: 'numeric' }) })
}

/** The items in their order, those of one day together. */
export function byDay<T>(items: T[], at: (item: T) => string): { day: string; items: T[] }[] {
  const days: { day: string; items: T[] }[] = []
  for (const item of items) {
    const day = dayName(at(item))
    if (days.at(-1)?.day === day) days.at(-1)!.items.push(item)
    else days.push({ day, items: [item] })
  }
  return days
}
