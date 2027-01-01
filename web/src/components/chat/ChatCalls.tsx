import { useContext, useMemo, useState, type ReactNode } from 'react'
import { ChevronRight } from 'lucide-react'
import { StateDot } from '@/components/StateDot'
import { errorMessage } from '@/lib/errorMessage'
import { useIsMobile } from '@/lib/useIsMobile'
import { cn } from '@/lib/utils'
import { VERBS } from '@/lib/verbs'
import { callMillis, changesOf, formatDuration, groupMillis, pathOf, summarize, type ChatCall } from './chatBlocks'
import { ChatChangeRow, focusRing, rowClass, type ChangeViews, type LoadEntry } from './ChatChange'
import { ChatPhotos } from './ChatPhotos'
import { OpenSubagent } from './subagentList'
import { CopyButton } from './ChatCopy'
import { showHidden, showOutput } from './showHidden'
import { useNow } from './useNow'
import { LOOKS } from '@/lib/sessionState'


/** How many lines of an output stand there before the user asks for all. */
const LINES_SHOWN = 12
/** So many lines of a change stand there, on a phone and on a computer. */
export const CHANGE_LINES = { phone: 12, computer: 20 }
/** Of so many changes in a group the diffs are open. */
export const CHANGES_OPEN = 3

interface ChatCallsProps {
  calls: ChatCall[]
  open: boolean
  onToggle: () => void
  /** The agent works, so a call without a result still runs. */
  live: boolean
  conversation: string
  loadEntry: LoadEntry
  views: ChangeViews
}

/** ChatCalls is what the agent did between two texts: one quiet line until it is opened, and
 *  below it the files that were changed. */
export function ChatCalls({ calls, open, onToggle, live, conversation, loadEntry, views }: ChatCallsProps) {
  const ms = groupMillis(calls)
  const limit = useIsMobile() ? CHANGE_LINES.phone : CHANGE_LINES.computer
  let changed = 0
  const rows = calls.flatMap((call) => {
    const changes = changesOf(call)
    // A merge can change hundreds of files that have no diff. Their names are there when asked for.
    const listed = changes.map((change, i) => ({ change, i })).filter(({ change }) => open || change.lines)
    const more = (call.result?.more_changes ?? 0) + changes.length - listed.length
    // An edit is its changes. A command is more than what it changed.
    const own = open && (tellsMore(call) || changes.length === 0) && <CallRow call={call} live={live} conversation={conversation} loadEntry={loadEntry} />
    return [
      own && { key: 'call', row: own },
      ...listed.map(({ change, i }) => ({
        key: String(i),
        row: <ChatChangeRow conversation={conversation} entry={call.resultId ?? call.id} index={i} change={change} path={pathOf(call, change)} opens={Boolean(change.diff) && changed++ < CHANGES_OPEN} limit={limit} views={views} loadEntry={loadEntry} />,
      })),
      more > 0 && { key: 'more', row: <p className={cn(rowClass, 'text-muted-foreground')}>{`${more.toLocaleString()} ${listed.length > 0 ? 'more ' : ''}file${more === 1 ? '' : 's'} changed, without a diff`}</p> },
    ]
      .filter((r) => r !== false)
      .map(({ key, row }) => (
        <div key={`${call.id}/${key}`} data-anchor={`${call.id}/${key}`} data-entry={call.id}>
          {row}
        </div>
      ))
  })
  return (
    <section className="-mx-1.5 md:-mx-2.5">
      <button
        type="button"
        data-anchor={`${calls[0].id}/`}
        data-entry={calls[0].id}
        aria-expanded={open}
        onClick={onToggle}
        data-tool-chip
        className={cn('flex w-fit max-w-full items-center gap-2 rounded-md px-1.5 py-1 text-left text-sm text-muted-foreground hover:bg-accent/70 hover:text-foreground min-tap-44 md:px-2.5', focusRing)}
      >
        <ChevronRight className={cn('h-4 w-4 shrink-0 transition-transform motion-reduce:transition-none', open && 'rotate-90')} />
        <span className="min-w-0 flex-1 truncate">{summarize(calls)}</span>
        {ms !== undefined && <span className="shrink-0 tabular-nums">{formatDuration(ms)}</span>}
      </button>
      {rows.length > 0 && <div className="mx-1.5 mt-1 divide-y divide-border overflow-hidden rounded-2xl glass md:mx-2.5">{rows}</div>}
    </section>
  )
}

/** There is more to a call than the files that it changed. */
const tellsMore = ({ tool, result }: ChatCall) => tool.verb !== 'edit' || Boolean(result?.output)

function CallRow({ call, live, conversation, loadEntry }: Omit<ChatCallsProps, 'calls' | 'open' | 'onToggle' | 'views'> & { call: ChatCall }) {
  const { tool, result } = call
  const [open, setOpen] = useState(false)
  const openAgent = useContext(OpenSubagent)(call)
  if (tool.verb === 'ask') return null
  const Target = tool.verb === 'agent' || tool.verb === 'other' ? 'span' : 'code'
  const more = Boolean(tool.input || result?.output || call.photos)
  const row = (
    <>
      <span className="w-[52px] shrink-0 text-muted-foreground">{VERBS[tool.verb]}</span>
      <Target dir={Target === 'code' ? 'ltr' : undefined} className={cn('min-w-0 flex-1 truncate', Target === 'code' && 'text-[13px]')}>{showHidden(tool.target)}</Target>
      <CallEnd call={call} live={live} />
    </>
  )
  if (openAgent) {
    return (
      <button type="button" onClick={openAgent} className={cn(rowClass, 'hover:bg-accent/50', focusRing)}>
        {row}
        <span className="sr-only">Read along</span>
        <ChevronRight className="-ml-1 h-4 w-4 shrink-0 text-muted-foreground" />
      </button>
    )
  }
  return (
    <div>
      {more ? (
        <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className={cn(rowClass, 'hover:bg-accent/50', focusRing)}>
          {row}
        </button>
      ) : (
        <div className={rowClass}>{row}</div>
      )}
      {open && more && (
        <div data-code className="border-t border-border bg-background/60">
          <CallBody call={call} conversation={conversation} loadEntry={loadEntry} />
        </div>
      )}
    </div>
  )
}

/** CallEnd says in a word what came of the call. */
function CallEnd({ call, live }: { call: ChatCall; live: boolean }) {
  const { tool, result } = call
  const running = result ? result.status === 'running' : live
  const now = useNow(running)
  let end: ReactNode = null
  const ms = callMillis(call)
  if (running) {
    const since = Date.parse(call.startedAt ?? '')
    end = (
      <>
        <StateDot tone={LOOKS.running.tone} label="Running" />
        {Number.isFinite(since) && formatDuration(Math.max(0, now - since))}
      </>
    )
  } else if (result?.status === 'failed') {
    end = <span className="text-destructive-text">failed</span>
  } else if (tool.verb === 'read' && result?.lines) {
    end = `${result.lines} lines`
  } else if (ms !== undefined) {
    end = formatDuration(ms)
  }
  return <span className="flex shrink-0 items-center gap-2.5 text-[13px] tabular-nums text-muted-foreground">{end}</span>
}

/** CallBody is what a call printed: the end of it, until the user asks for all. */
export function CallBody({ call, conversation, loadEntry }: { call: ChatCall; conversation: string; loadEntry: LoadEntry }) {
  const [whole, setWhole] = useState<{ input?: string; output?: string; cut?: boolean } | null>(null)
  const [state, setState] = useState<'' | 'loading' | string>('')
  const input = whole?.input ?? call.tool.input
  const output = whole?.output ?? call.result?.output ?? ''
  const text = useMemo(() => showOutput(output), [output])
  const lines = text.split('\n')
  const shown = whole ? text : lines.slice(-LINES_SHOWN).join('\n')
  const total = Math.max(call.result?.lines ?? 0, lines.length)
  const more = !whole && (call.cut || lines.length > LINES_SHOWN)

  const showAll = async () => {
    if (!call.cut) return setWhole({})
    setState('loading')
    try {
      const [tool, result] = await Promise.all([loadEntry(call.id), call.resultId && call.resultId !== call.id ? loadEntry(call.resultId) : undefined])
      const from = result ?? tool
      setWhole({ input: tool.tool?.input, output: from.result?.output, cut: from.cut || tool.cut })
      setState('')
    } catch (error) {
      setState(errorMessage(error))
    }
  }

  return (
    <>
      {input && <pre className="overflow-x-auto border-b border-border px-3 py-2.5 text-[12.5px] leading-relaxed md:text-[13px]">{showHidden(input)}</pre>}
      {call.photos > 0 && call.resultId && (
        <div className="px-3 pb-3">
          <ChatPhotos conversation={conversation} entry={call.resultId} count={call.photos} />
        </div>
      )}
      {output && (
        <pre className="max-h-[70vh] overflow-auto px-3 py-2.5 text-[12.5px] leading-relaxed [tab-size:4] md:text-[13px]" tabIndex={0} aria-label="Output">
          {shown}
        </pre>
      )}
      <div className="flex flex-wrap items-center gap-x-3 px-1 text-[13px] text-muted-foreground empty:hidden">
        {more && (
          <button type="button" aria-expanded={false} aria-busy={state === 'loading'} disabled={state === 'loading'} onClick={() => void showAll()} className={cn('min-h-9 rounded-sm px-2 font-medium text-primary min-tap-44', focusRing)}>
            {state === 'loading' ? 'Loading…' : lines.length > LINES_SHOWN || total > lines.length ? `Show all ${total} lines` : 'Show all'}
          </button>
        )}
        {output && <CopyButton text={output} what="this output" />}
        {whole?.cut && <span className="px-2">This is the first part. The rest is too long to show here.</span>}
        {state && state !== 'loading' && <span role="alert" className="px-2 text-destructive-text">{state}</span>}
      </div>
    </>
  )
}
