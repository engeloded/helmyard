import { useAway } from '@/hooks/useAway'
import type { Snapshot } from '@/api/types'
import { agentFailed } from '@/lib/agentEnd'

const WORDS = ['No', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten']
const inWords = (count: number) => WORDS[count] ?? String(count)

/** What needs the user, and how many sessions do not, in short sentences. */
export function summarize({ needs_you, sessions: all }: Pick<Snapshot, 'needs_you' | 'sessions'>, isAway: (id: string) => boolean = () => false): [string, string] {
  const sessions = all.filter(({ id }) => !isAway(id))
  const away = all.length - sessions.length
  const waiting = new Set(needs_you.map((wait) => wait.ledger_id ?? wait.key))
  const others = sessions.filter((s) => !waiting.has(s.id))
  const failed = others.filter(agentFailed).length
  const ended = others.filter((s) => s.agent_exited).length - failed
  const paused = others.filter((s) => s.paused && !s.agent_exited).length
  const fine = others.length - failed - ended - paused
  const count = waiting.size
  const say = (n: number, one: string, more: string) => (n === 0 ? '' : `${inWords(n)} ${n === 1 ? one : more}.`)
  // Nobody asks anything there, and yet the user has to look.
  const onlyFailed = count === 0 && failed > 0
  const needs = onlyFailed ? say(failed, 'agent has failed', 'agents have failed') : count === 0 ? 'Nothing needs you.' : say(count, 'session needs you', 'sessions need you')
  const rest = [
    count === 0 ? say(fine, 'is live', 'are live') : say(fine, 'is fine', 'are fine'),
    say(paused, 'is paused', 'are paused'),
    onlyFailed ? '' : say(failed, 'has failed', 'have failed'),
    say(ended, 'has ended', 'have ended'),
    say(away, 'is out of reach', 'are out of reach'),
  ].filter(Boolean)
  return [needs, rest.length === 0 && count === 0 ? 'No session is live.' : rest.join(' ')]
}

/** The first line of the home page. */
export function YardSummary({ snapshot }: { snapshot: Snapshot | null }) {
  const isAway = useAway()
  const [needs, rest] = snapshot ? summarize(snapshot, isAway) : ['', '']
  return (
    <p className="min-h-[2lh] text-[1.75rem] font-semibold leading-[1.08] tracking-[-0.035em] md:pt-2 md:text-[2.625rem]">
      <span className="block">{needs}</span>
      <span className="block text-muted-foreground">{rest}</span>
    </p>
  )
}
