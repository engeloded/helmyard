import { useEffect, useRef } from 'react'
import type { ConfigProblem } from '@/api/types'
import { cn } from '@/lib/utils'

const MIN_LINES = 12

/** YamlEditor is the text of the file with the numbers of its lines. It is as high as the text, so
 *  that only the page scrolls. `goTo` puts the caret on a line. */
export function YamlEditor({ text, problems, goTo, onChange, readOnly, label = 'Text of the configuration file' }: {
  text: string
  problems: ConfigProblem[]
  goTo?: { line: number }
  onChange?: (text: string) => void
  readOnly?: boolean
  label?: string
}) {
  const area = useRef<HTMLTextAreaElement>(null)
  const numbers = useRef<HTMLOListElement>(null)
  const wrong = new Set(problems.map((p) => p.line))
  const count = Math.max(MIN_LINES, text.split('\n').length)

  useEffect(() => {
    const el = area.current
    if (!goTo || !el) return
    const lines = el.value.split('\n')
    const at = lines.slice(0, goTo.line - 1).reduce((sum, line) => sum + line.length + 1, 0)
    el.focus({ preventScroll: true })
    el.setSelectionRange(at, at + (lines[goTo.line - 1]?.length ?? 0))
    numbers.current?.children[goTo.line - 1]?.scrollIntoView?.({ block: 'center' })
  }, [goTo])

  return (
    <div className="flex overflow-hidden rounded-2xl border border-input bg-card font-mono text-base leading-6 focus-within:ring-2 focus-within:ring-ring md:text-[13px]">
      <ol ref={numbers} aria-hidden="true" className="shrink-0 select-none border-r border-border py-3 text-right text-xs leading-6 text-muted-foreground">
        {Array.from({ length: count }, (_, i) => (
          <li key={i} data-wrong={wrong.has(i + 1) || undefined} className={cn('h-6 px-2', wrong.has(i + 1) && 'bg-destructive text-destructive-foreground')}>
            {i + 1}
          </li>
        ))}
      </ol>
      <textarea
        ref={area}
        aria-label={label}
        aria-invalid={problems.length > 0}
        className="min-w-0 flex-1 resize-none overflow-x-auto overflow-y-hidden bg-transparent px-3 pb-6 pt-3 text-foreground outline-none"
        rows={count}
        wrap="off"
        spellCheck={false}
        autoCapitalize="none"
        autoCorrect="off"
        autoComplete="off"
        value={text}
        readOnly={readOnly}
        onChange={(e) => onChange?.(e.target.value)}
      />
    </div>
  )
}
