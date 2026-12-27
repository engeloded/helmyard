import type { LucideIcon } from 'lucide-react'

export interface PaletteItem {
  id: string
  /** The heading it stands under. */
  section: string
  label: string
  /** What tells it from others of that label. */
  hint?: string
  /** What else it is found by. */
  words?: string
  icon: LucideIcon
  /** Something that waits for the user. */
  urgent?: boolean
  /** Only a search brings it. */
  hidden?: boolean
  /** The daemon found it, by what may not stand here. */
  found?: boolean
  /** A way on that fits every search, and stands after what fits this one. */
  last?: boolean
  /** It is a link to another site, which opens beside this page. */
  href?: string
  run: () => void
}

export interface PaletteSection {
  title: string
  items: PaletteItem[]
}

const SHOWN_PER_SECTION = 8

/** How well an item fits, the less the better; undefined when it does not. */
function fit(item: PaletteItem, words: string[]): number | undefined {
  if (item.last) return 4
  const label = item.label.toLowerCase()
  const all = `${label} ${item.hint ?? ''} ${item.words ?? ''} ${item.section}`.toLowerCase()
  if (!words.every((word) => all.includes(word))) return item.found ? 3 : undefined
  if (label.startsWith(words[0])) return 0
  return words.every((word) => label.includes(word)) ? 1 : 2
}

/** paletteSections gives what fits the search, the section with the best item first. Without a
 *  search it is what is there to begin with, in the order of the items. */
export function paletteSections(items: PaletteItem[], query: string): PaletteSection[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  const fitting = items.flatMap((item) => {
    const score = words.length === 0 ? (item.hidden ? undefined : 0) : fit(item, words)
    return score === undefined ? [] : { item, score }
  })
  const titles = [...new Set(fitting.map(({ item }) => item.section))]
  return titles
    .map((title) => fitting.filter(({ item }) => item.section === title).sort((a, b) => a.score - b.score))
    .sort((a, b) => a[0].score - b[0].score)
    .map((found) => ({ title: found[0].item.section, items: found.slice(0, SHOWN_PER_SECTION).map(({ item }) => item) }))
}
