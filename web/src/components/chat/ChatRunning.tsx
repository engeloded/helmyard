import { useCallback, useEffect, useState } from 'react'
import { SquareTerminal } from 'lucide-react'
import { getChatRunning } from '@/api/client'
import type { RunningCommand } from '@/api/types'
import { StateDot } from '@/components/StateDot'
import { Button } from '@/components/ui/button'
import { formatDuration } from './chatBlocks'
import { ChatList } from './ChatList'
import { showHidden, showOutput } from './showHidden'
import { useNow } from './useNow'
import { usePolled } from './usePolled'
import { LOOKS } from '@/lib/sessionState'

interface Running {
  commands: RunningCommand[]
  /** The commands come with their output. */
  withOutput: boolean
}

const NOTHING: Running = { commands: [], withOutput: false }

/** useRunning has the commands that go on in a session, and with the list open
 *  also what they write. */
export function useRunning(sessionId: string, live: boolean, isOpen: boolean): Running {
  const read = useCallback(async () => ({ commands: await getChatRunning(sessionId, isOpen), withOutput: isOpen }), [sessionId, isOpen])
  const known = usePolled(read, live, live)
  return (live && known) || NOTHING
}

/** RunningButton says how many commands run, and is not there when none does. */
export function RunningButton({ count, isOpen, onOpen }: { count: number; isOpen: boolean; onOpen: (open: boolean) => void }) {
  if (count === 0) return null
  return (
    <Button variant="ghost" size="sm" className="min-tap-44 shrink-0 gap-2" aria-label={`${count} running command${count === 1 ? '' : 's'}`} aria-expanded={isOpen} onClick={() => onOpen(!isOpen)}>
      <SquareTerminal aria-hidden="true" className="h-4 w-4 shrink-0" />
      {count} running
    </Button>
  )
}

/** RunningList shows the commands and the end of what each wrote. It is only for reading. */
export function RunningList({ running: { commands, withOutput }, onClose }: { running: Running; onClose: () => void }) {
  const isEmpty = commands.length === 0
  // The last one has ended. A list with nothing in it would come back with the next command.
  useEffect(() => {
    if (isEmpty) onClose()
  }, [isEmpty, onClose])
  if (isEmpty) return null
  return (
    <ChatList title="Running commands" says="They run in this session." readOnly onClose={onClose}>
      {commands.map((c) => (
        <li key={c.id} className="space-y-1.5 border-b border-border px-4 py-2.5 last:border-b-0">
          <p className="line-clamp-3 whitespace-pre-wrap font-mono text-[13px] leading-5 [overflow-wrap:anywhere]">{showHidden(c.command)}{c.name_only && ' …'}</p>
          {c.name_only && <p className="text-[13px] text-muted-foreground">Its full command isn’t known.</p>}
          <Since command={c} />
          {(withOutput || c.output_with) && <Output command={c} />}
        </li>
      ))}
    </ChatList>
  )
}

function Since({ command }: { command: RunningCommand }) {
  const now = useNow(true)
  const [started] = useState(() => new Date(command.started_at))
  const isToday = started.toDateString() === new Date(now).toDateString()
  return (
    <p className="flex flex-wrap items-center gap-x-2 text-[13px] tabular-nums text-muted-foreground">
      <StateDot tone={LOOKS.running.tone} label="" />
      <time dateTime={command.started_at}>
        Since {started.toLocaleString([], { ...(!isToday && { day: 'numeric', month: 'short' }), hour: '2-digit', minute: '2-digit' })}
      </time>
      <span>{formatDuration(Math.max(1000, now - started.getTime()))}</span>
      {command.by_subagent && <span>By a subagent</span>}
    </p>
  )
}

const LAST_LINES = 8
const MAX_LINE = 300

function lastLines(output: string): string {
  const lines = showOutput(output).trimEnd().split('\n').slice(-LAST_LINES)
  return lines.map((line) => (line.length > MAX_LINE ? `${line.slice(0, MAX_LINE)}…` : line)).join('\n')
}

function Output({ command: { output, not_text: notText, output_with: agent } }: { command: RunningCommand }) {
  const text = lastLines(output ?? '')
  if (text) return <pre className="whitespace-pre-wrap rounded-md bg-muted px-3 py-2 font-mono text-[12px] leading-[18px] [overflow-wrap:anywhere]">{text}</pre>
  return <p className="text-[13px] text-muted-foreground">{agent ? `${agent} shows its output when the command ends.` : notText ? 'Its output is no text.' : 'No output yet.'}</p>
}
