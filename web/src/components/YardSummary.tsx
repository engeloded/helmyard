import type { ServerStatus } from '@/api/servers'
import type { Snapshot } from '@/api/types'
import { agentFailed } from '@/lib/agentEnd'
import { isAway, isQuestion, viewOf, waitFor, type SessionView } from '@/lib/sessionState'

const WORDS = ['No', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten']
const inWords = (count: number) => WORDS[count] ?? String(count)

/** What needs the user, and how the other sessions stand, in short sentences. */
export function summarize(snapshot: Pick<Snapshot, 'needs_you' | 'sessions'>, servers?: ServerStatus[]): [string, string] {
  const { needs_you, sessions } = snapshot
  const questions = new Set(needs_you.filter(isQuestion).map((wait) => wait.ledger_id ?? wait.key))
  const others = sessions.filter((s) => !questions.has(s.id))
  const views = others.map((s) => viewOf(s, waitFor(snapshot as Snapshot, s.id), isAway(s.id, servers)))
  const of = (view: SessionView) => views.filter((one) => one === view).length
  const failed = others.filter((s) => agentFailed(s) && !isAway(s.id, servers)).length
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
    say(of('away'), 'is out of reach', 'are out of reach'),
    say(of('open') + of('starting') + of('stopping'), 'is open', 'are open'),
  ].filter(Boolean)
  return [needs, rest.length === 0 && count === 0 ? 'No session is live.' : rest.join(' ')]
}

/** The first line of the home page. */
export function YardSummary({ snapshot, servers }: { snapshot: Snapshot | null; servers?: ServerStatus[] }) {
  const [needs, rest] = snapshot ? summarize(snapshot, servers) : ['', '']
  return (
    <p className="min-h-[2lh] text-[1.75rem] font-semibold leading-[1.08] tracking-[-0.035em] md:pt-2 md:text-[2.625rem]">
      <span className="block">{needs}</span>
      <span className="block text-muted-foreground">{rest}</span>
    </p>
  )
}
