import { memo, useMemo, useState } from 'react'
import type { ChatChange, ChatEntry } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'
import { cn } from '@/lib/utils'
import { parseDiff, type DiffRow } from './chatBlocks'
import { showHidden } from './showHidden'

/** Each line of a change is an element, so more would make the page slow. */
export const DIFF_LINES_SHOWN = 2000

export type LoadEntry = (id: string) => Promise<ChatEntry>

export const focusRing = 'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring'
export const rowClass = 'flex w-full items-center gap-2.5 px-3 py-[7px] text-left text-sm min-tap-44'

const KINDS: Record<NonNullable<ChatChange['kind']> | 'edit', string> = { edit: 'Edit', new: 'New', deleted: 'Deleted' }

/** How the user left a change: rows come and go while the conversation is read. */
export interface ChangeView {
  open: boolean
  /** The whole diff, once the user asked for it. */
  whole?: string
}
export type ChangeViews = Map<string, ChangeView>

interface ChatChangeProps {
  conversation: string
  /** The entry that holds the result, and which of its changes this is. */
  entry: string
  index: number
  change: ChatChange
  path: string
  /** Open, unless the user has seen it before and closed it. */
  opens: boolean
  /** How many lines stand there before the user asks for all. */
  limit: number
  views: ChangeViews
  loadEntry: LoadEntry
}

interface ChangeHeadProps {
  kind?: ChatChange['kind']
  name: string
  added?: number
  removed?: number
  counts: boolean
  note?: string
}

/** ChangeHead is what a row says about a changed file before it is opened. */
export function ChangeHead({ kind, name, added, removed, counts, note }: ChangeHeadProps) {
  const at = name.lastIndexOf('/') + 1
  return (
    <>
      <span className="w-[52px] shrink-0 text-muted-foreground">{KINDS[kind ?? 'edit']}</span>
      <code dir="ltr" title={name} className="flex min-w-0 flex-1 text-[13px]">
        {/* The name says more than the folders, so those give way. */}
        <span className="min-w-0 shrink-[9999] truncate text-muted-foreground">{name.slice(0, at)}</span>
        <span className="min-w-0 truncate">{name.slice(at)}</span>
      </code>
      <span className="flex shrink-0 items-center gap-2.5 text-[13px] tabular-nums text-muted-foreground">
        {counts ? (
          <>
            <span className="text-success">+{added ?? 0}</span>
            <span className="text-destructive-text">−{removed ?? 0}</span>
          </>
        ) : (
          note
        )}
      </span>
    </>
  )
}

/** ChatChangeRow is one changed file with its diff. */
export const ChatChangeRow = memo(function ChatChangeRow({ conversation, entry, index, change, path, opens, limit, views, loadEntry }: ChatChangeProps) {
  const key = `${conversation}/${entry}/${index}`
  const [view, setView] = useState<ChangeView>(() => {
    const known = views.get(key) ?? { open: opens }
    views.set(key, known)
    return known
  })
  const [loading, setLoading] = useState(false)
  const [problem, setProblem] = useState('')
  const keep = (next: ChangeView) => {
    views.set(key, next)
    setView(next)
  }
  const total = change.lines ?? 0
  /** So much of it the page has. */
  const here = useMemo(() => parseDiff(change.diff ?? '').filter(isLine).length, [change.diff])
  const loadAll = async () => {
    if (here >= total) return keep({ open: true, whole: change.diff })
    if (loading) return
    setLoading(true)
    setProblem('')
    try {
      const whole = (await loadEntry(entry)).result?.changes?.[index]?.diff ?? ''
      // The user may have closed it meanwhile.
      keep({ open: views.get(key)?.open ?? false, whole })
    } catch (error) {
      setProblem(errorMessage(error))
    }
    setLoading(false)
  }
  const toggle = () => {
    if (!view.open && view.whole === undefined && here < Math.min(limit, total)) void loadAll()
    keep({ ...view, open: !view.open })
  }
  const name = showHidden(path)
  const note = total === 0 && change.kind !== 'new' ? 'no diff kept' : undefined
  const head = <ChangeHead kind={change.kind} name={name} added={change.added} removed={change.removed} counts={total > 0} note={note} />
  if (total === 0) return <div className={rowClass}>{head}</div>
  return (
    <>
      <button type="button" aria-expanded={view.open} onClick={toggle} className={cn(rowClass, 'hover:bg-accent/50', focusRing)}>
        {head}
      </button>
      {view.open && (
        <div data-code className="border-t border-border bg-background/60">
          <Diff diff={view.whole ?? change.diff ?? ''} limit={view.whole === undefined ? limit : DIFF_LINES_SHOWN} total={total} path={name} />
          {view.whole === undefined && total > Math.min(limit, here) && (
            <button type="button" aria-expanded={false} aria-busy={loading} disabled={loading} onClick={() => void loadAll()} className={cn('mx-1 min-h-9 rounded-sm px-2 text-[13px] font-medium text-primary min-tap-44', focusRing)}>
              {loading ? 'Loading…' : `Show all ${total.toLocaleString()} lines`}
            </button>
          )}
          {problem && <span role="alert" className="px-2 text-[13px] text-destructive-text">{problem}</span>}
        </div>
      )}
    </>
  )
})

/** How the lines end, when that is not as usual. Of lines that end in both ways it says nothing. */
function lineEnds(rows: DiffRow[]): string {
  const endsOf = (gone: DiffRow['sign']) => new Set(rows.filter((r) => isLine(r) && r.sign !== gone).map((r) => (r.text.endsWith('\r') ? 'CRLF' : 'LF')))
  const before = endsOf('+')
  const after = endsOf('-')
  if (before.size > 1 || after.size > 1) return ''
  const [from] = before
  const [to] = after
  if (from && to && from !== to) return `Line ends changed from ${from} to ${to}`
  return (to ?? from) === 'CRLF' ? 'CRLF line ends' : ''
}

const isLine = (row: DiffRow) => row.sign !== '@'

interface DiffProps {
  diff: string
  path: string
  limit?: number
  /** How many lines the whole diff has, when this one is a part of it. */
  total?: number
}

export function Diff({ diff, path, limit = DIFF_LINES_SHOWN, total }: DiffProps) {
  const { rows, shown, lines, ends } = useMemo(() => {
    const all = parseDiff(diff)
    let shown = 0
    let end = 0
    while (end < all.length && (shown < limit || !isLine(all[end]))) if (isLine(all[end++])) shown++
    while (end > 0 && !isLine(all[end - 1])) end--
    return { rows: all.slice(0, end), shown, lines: all.filter(isLine).length, ends: lineEnds(all) }
  }, [diff, limit])
  const hidden = (total ?? lines) - shown
  const isCut = limit === DIFF_LINES_SHOWN && hidden > 0
  if (rows.length === 0) return null
  return (
    <>
      <pre tabIndex={0} aria-label={`Changes in ${path}`} className={cn('overflow-x-auto overscroll-x-contain py-2 text-[12.5px] leading-relaxed [tab-size:4] md:text-[13px]', focusRing)}>
        <span className="block w-max min-w-full">
          {rows.map((row, n) =>
            isLine(row) ? (
              // The number is drawn, not written, so nobody copies it.
              <span
                key={n}
                data-line={row.line}
                className={cn(
                  'flex whitespace-pre pr-3 before:w-11 before:shrink-0 before:pr-3 before:text-right before:text-muted-foreground before:content-[attr(data-line)]',
                  row.sign === '+' && 'bg-success/15',
                  row.sign === '-' && 'bg-destructive/15 dark:bg-destructive/20',
                )}
              >
                <span className="w-4 shrink-0">{row.sign === '-' ? '−' : row.sign}</span>
                {showHidden(row.text.replace(/\r$/, ''))}
              </span>
            ) : (
              <span key={n} className="block select-none pl-6 text-muted-foreground">⋯</span>
            ),
          )}
        </span>
      </pre>
      {ends && <p className="px-3 pb-2 text-[13px] text-muted-foreground">{ends}</p>}
      {isCut && <p className="px-3 pb-2 text-[13px] text-muted-foreground">{hidden.toLocaleString()} more lines are too many to show here.</p>}
    </>
  )
}
