import { cn } from '@/lib/utils'

const RULE = /^\s*[─━═╌╍┄┅┈┉▔▁]{3,}\s*$/

/** Without the rules and the empty rows at both ends, which only frame it. */
function withoutFrame(rows: string[]): string[] {
  const says = (row: string) => row.trim() !== '' && !RULE.test(row)
  const first = rows.findIndex(says)
  return first < 0 ? rows : rows.slice(first, rows.findLastIndex(says) + 1)
}

/** ScreenText is text from the agent's screen. A line drawn across that is cut here, since it would
 *  wrap into several. */
export function ScreenText({ text, whole = false, className, ...label }: { text: string; /** It is all there is, so a frame can go. */ whole?: boolean; className?: string; 'aria-label'?: string }) {
  const rows = whole ? withoutFrame(text.split('\n')) : text.split('\n')
  const parts: { isRule: boolean; rows: string[] }[] = []
  for (const row of rows) {
    const isRule = RULE.test(row)
    const last = parts.at(-1)
    if (last?.isRule === isRule) last.rows.push(row)
    else parts.push({ isRule, rows: [row] })
  }
  return (
    <pre {...label} className={cn('whitespace-pre-wrap break-words [overflow-wrap:anywhere]', className)}>
      {parts.map((part, i) => (
        <span key={i} data-rule={part.isRule || undefined} className={cn('block', part.isRule && 'overflow-hidden whitespace-pre [overflow-wrap:normal]')}>{`${part.rows.join('\n')}\n`}</span>
      ))}
    </pre>
  )
}
