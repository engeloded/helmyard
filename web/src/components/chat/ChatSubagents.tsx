import { useEffect, useRef } from 'react'
import { ChevronLeft } from 'lucide-react'
import type { ChatSubagent } from '@/api/types'
import { StateDot, type DotTone } from '@/components/StateDot'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { formatDuration } from './chatBlocks'
import { ChatList } from './ChatList'
import type { Subagent, SubagentState as State } from './subagentList'
import { showHidden } from './showHidden'
import { useNow } from './useNow'
import { LOOKS } from '@/lib/sessionState'
import { Alert } from '@/components/ui/alert'

const STATES: Record<State, { tone: DotTone; says: string }> = {
  running: { tone: LOOKS.running.tone, says: 'Working' },
  done: { tone: LOOKS.idle.tone, says: 'Done' },
  failed: { tone: LOOKS.ended.tone, says: 'Failed or stopped' },
  left: { tone: LOOKS.ended.tone, says: 'Ended with the session' },
  ended: { tone: LOOKS.idle.tone, says: 'Ended' },
}

/** SubagentState says in a few words how a subagent stands, and how long it worked. */
export function SubagentState({ agent }: { agent: Pick<Subagent, 'state' | 'started_at' | 'ended_at'> }) {
  const { tone, says } = STATES[agent.state]
  const isRunning = agent.state === 'running'
  const now = useNow(isRunning)
  const ms = (isRunning ? now : Date.parse(agent.ended_at ?? '')) - Date.parse(agent.started_at ?? '')
  return (
    <span className="flex shrink-0 items-center gap-2 text-[13px] tabular-nums text-muted-foreground">
      <StateDot tone={tone} label="" />
      {says}
      {Number.isFinite(ms) && ` ${formatDuration(Math.max(1000, ms))}`}
    </span>
  )
}

interface SubagentListProps {
  agents: ChatSubagent[]
  /** The one that is open, empty for the main agent. */
  shown: string
  /** null for the main agent. */
  onPick: (agent: Subagent | null) => void
  onClose: () => void
}

/** SubagentList has the main agent and the subagents, to go from one to another. */
export function SubagentList({ agents, shown, onPick, onClose }: SubagentListProps) {
  const pick = (agent: Subagent | null) => {
    onClose()
    onPick(agent)
  }
  return (
    <ChatList title="Agents" says="Open one to read along." onClose={onClose}>
      <li>
        <Row title="Main agent" isShown={shown === ''} onClick={() => pick(null)} />
      </li>
      {agents.map((agent) => (
        <li key={agent.call}>
          <Row title={agent.title || 'Agent'} depth={(agent.depth ?? 0) + 1} agent={agent} isShown={agent.id === shown} onClick={agent.id ? () => pick({ ...agent, id: agent.id! }) : undefined} />
        </li>
      ))}
    </ChatList>
  )
}

function Row({ title, depth = 0, agent, isShown, onClick }: { title: string; depth?: number; agent?: ChatSubagent; isShown: boolean; onClick?: () => void }) {
  return (
    <button
      type="button"
      // Its conversation has not begun.
      disabled={!onClick}
      aria-current={isShown || undefined}
      onClick={onClick}
      style={{ paddingLeft: `${16 + depth * 16}px` }}
      className={cn('flex min-h-10 w-full items-center gap-3 pr-4 text-left text-sm hover:bg-accent/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring min-tap-44', isShown && 'bg-accent font-medium')}
    >
      <span className="min-w-0 flex-1 truncate">{showHidden(title)}</span>
      {agent && <SubagentState agent={agent} />}
    </button>
  )
}

/** SubagentBar stands above the conversation of a subagent, so that nobody takes it for the main one. */
export function SubagentBar({ agent, asks, onBack }: { agent: Subagent; asks: boolean; onBack: () => void }) {
  const back = useRef<HTMLButtonElement>(null)
  useEffect(() => back.current?.focus({ preventScroll: true }), [])
  return (
    <div className="shrink-0 border-b border-border bg-primary/10">
      <div className="mx-auto flex w-full max-w-[808px] items-center gap-1 px-1.5 py-0.5 md:px-3.5">
        <Button ref={back} variant="ghost" size="sm" className="min-tap-44 shrink-0 gap-1 pl-1.5 pr-2.5" onClick={onBack}>
          <ChevronLeft className="h-4 w-4" />
          Main agent
        </Button>
        <h2 className="min-w-0 flex-1 truncate text-sm font-semibold">{showHidden(agent.title || 'Agent')}</h2>
      </div>
      {asks && (
        <Alert variant="warning" role="status" className="rounded-none border-x-0 border-b-0 p-0 text-foreground">
          <div className="mx-auto flex w-full max-w-[808px] items-center gap-3 py-0.5 pl-4 pr-1.5 text-sm md:pl-6 md:pr-3.5">
            <StateDot tone={LOOKS.needs_you.tone} label="" />
            <span className="min-w-0 flex-1">The main agent needs you</span>
            <Button variant="ghost" size="sm" className="min-tap-44 shrink-0 font-semibold" onClick={onBack}>
              Answer
            </Button>
          </div>
        </Alert>
      )}
    </div>
  )
}
