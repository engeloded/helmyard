import { splitMatches } from '@/lib/marks'

/** A text in which what was searched for stands out. */
export function Marked({ text, query }: { text: string; query?: string }) {
  if (!query) return text
  return splitMatches(text, query).map((part, i) =>
    i % 2 === 1 ? (
      <mark key={i} className="rounded-sm bg-primary/20 text-inherit">
        {part}
      </mark>
    ) : (
      part
    ),
  )
}
