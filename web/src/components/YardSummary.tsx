import { useAway } from '@/hooks/useAway'
import type { Snapshot } from '@/api/types'
import { agentFailed } from '@/lib/agentEnd'
import { isQuestion, viewOf, waitFor, type SessionView } from '@/lib/sessionState'

const WORDS = ['No', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten']
const inWords = (count: number) => WORDS[count] ?? String(count)

/** What needs the user, and how the other sessions stand, in short sentences. */
export function summarize(snapshot: Pick<Snapshot, 'needs_you' | 'sessions'>, isAway: (id: string) => boolean = () => false): [string, string] {
  // What a server that is away had is not known, so it counts only as out of reach.
  const needs_you = snapshot.needs_you.filter((wait) => !isAway(wait.key))
  const sessions = snapshot.sessions.filter(({ id }) => !isAway(id))
  const away = snapshot.sessions.length - sessions.length
  const questions = new Set(needs_you.filter(isQuestion).map((wait) => wait.ledger_id ?? wait.key))
  const others = sessions.filter((s) => !questions.has(s.id))
  const views = others.map((s) => viewOf(s, waitFor(snapshot as Snapshot, s.id)))
  const of = (view: SessionView) => views.filter((one) => one === view).length
  const failed = others.filter(agentFailed).length
  const ended = of('ended') - failed
  const here = new Set(sessions.map((s) => s.id))
  // A finished turn of an agent that the app did not start has no session here.
  const outside = new Set(needs_you.filter((wait) => !isQuestion(wait) && !(wait.ledger_id && here.has(wait.ledger_id))).map((wait) => wait.ledger_id ?? wait.key))
  const count = questions.size
  const say = (n: number, one: string, more: string) => (n === 0 ? '' : `${inWords(n)} ${n === 1 ? one : more}.`)
  // Nobody asks anything there, and yet the user has to look.
  const onlyFailed = count === 0 && failed > 0
  const needs = onlyFailed ? say(failed, 'agent has failed', 'agents have failed') : count === 0 ? 'Nothing needs you.' : say(count, 'session needs you', 'sessions need you')
  const rest = [
    say(of('finished') + outside.size, 'has finished', 'have finished'),
    say(of('running'), 'is running', 'are running'),
    say(of('idle'), 'is idle', 'are idle'),
    say(of('paused'), 'is paused', 'are paused'),
    onlyFailed ? '' : say(failed, 'has failed', 'have failed'),
    say(ended, 'has ended', 'have ended'),
    say(of('open') + of('starting') + of('stopping'), 'is open', 'are open'),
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
