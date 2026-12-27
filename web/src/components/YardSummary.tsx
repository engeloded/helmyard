import type { Snapshot } from '@/api/types'

const WORDS = ['No', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten']
const inWords = (count: number) => WORDS[count] ?? String(count)

/** What needs the user, and how many sessions do not, in short sentences. */
export function summarize({ needs_you, sessions }: Pick<Snapshot, 'needs_you' | 'sessions'>): [string, string] {
  const waiting = new Set(needs_you.map((wait) => wait.ledger_id ?? wait.key))
  const others = sessions.filter((s) => !waiting.has(s.id))
  const paused = others.filter((s) => s.paused).length
  const fine = others.length - paused
  const count = waiting.size
  const needs = count === 0 ? 'Nothing needs you.' : `${inWords(count)} ${count === 1 ? 'session needs' : 'sessions need'} you.`
  const stopped = `${inWords(paused)} ${paused === 1 ? 'is' : 'are'} paused.`
  if (fine === 0 && paused > 0) return [needs, stopped]
  if (fine === 0) return [needs, sessions.length === 0 && count === 0 ? 'No session is live.' : '']
  const rest = `${inWords(fine)} ${fine === 1 ? 'is' : 'are'} ${count === 0 ? 'live' : 'fine'}.`
  return [needs, paused > 0 ? `${rest} ${stopped}` : rest]
}

/** The first line of the home page. */
export function YardSummary({ snapshot }: { snapshot: Snapshot | null }) {
  const [needs, rest] = snapshot ? summarize(snapshot) : ['', '']
  return (
    <p className="min-h-[2lh] text-[1.75rem] font-semibold leading-[1.08] tracking-[-0.035em] md:pt-2 md:text-[2.625rem]">
      <span className="block">{needs}</span>
      <span className="block text-muted-foreground">{rest}</span>
    </p>
  )
}
