import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { ChevronDown, ChevronRight, CircleCheck, CircleHelp, CircleOff, CircleX, ExternalLink, KeyRound, LoaderCircle } from 'lucide-react'
import type { McpServer, ServerAction, ServersPage } from '@/api/types'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { SETTLE_MS, type AgentDialog } from './chatDialog'

const STATES = {
  on: { word: 'Connected', Icon: CircleCheck, tone: 'text-success' },
  connecting: { word: 'Connecting', Icon: LoaderCircle, tone: 'text-muted-foreground' },
  failed: { word: 'Failed', Icon: CircleX, tone: 'text-destructive-text' },
  'sign-in': { word: 'Needs sign-in', Icon: KeyRound, tone: 'text-warning-foreground' },
  off: { word: 'Off', Icon: CircleOff, tone: 'text-muted-foreground' },
} as const

export function serversTitle({ kind, title }: ServersPage): string {
  switch (kind) {
    case 'list':
    case 'loading':
    case 'unread':
      return 'MCP servers'
    case 'tools':
      return title ? `Tools of ${title}` : 'Tools of the server'
    case 'sign-in':
      return title ? `Sign in to ${title}` : 'Sign in to the server'
    default:
      return title || 'MCP server'
  }
}

/** Esc closes what is open. From the page of a server it only goes back to the one before. */
export const isOnlyPage = (page: ServersPage | undefined) => !page || page.kind === 'list' || page.kind === 'unread'

/** ChatServers is one page of the agent's own menu of MCP servers. A tap goes on in that menu.
 *  Without the screen it is an answer that only tells. */
export function ChatServers({ page, screen }: { page: ServersPage; screen?: AgentDialog }) {
  const { servers = [], facts = [], actions = [], tools = [], notes = [] } = page
  const [asks, setAsks] = useState<ServerAction | null>(null)
  // The answer comes up where the finger is, so a double tap must not reach it.
  const [canConfirm, setCanConfirm] = useState(false)
  useEffect(() => {
    if (!asks) return
    const timer = setTimeout(() => setCanConfirm(true), SETTLE_MS)
    return () => {
      clearTimeout(timer)
      setCanConfirm(false)
    }
  }, [asks])
  // What counts for other sessions has to be read first, also on a page that a tap here led to.
  const reaching = actions.filter((a) => a.reach).map((a) => a.line).join('\n')
  const [read, setRead] = useState('')
  useEffect(() => {
    const timer = setTimeout(() => setRead(reaching), SETTLE_MS)
    return () => clearTimeout(timer)
  }, [reaching])
  const isUnread = (a: ServerAction) => Boolean(a.reach) && read !== reaching
  const act = (a: ServerAction) => {
    if (isUnread(a)) return
    if (asks?.line === a.line) {
      if (canConfirm) screen?.choose(a)
    } else if (a.loses) setAsks(a)
    else screen?.choose(a)
  }
  const more = (key: 'PageUp' | 'PageDown', count = 0, goesOn = false) =>
    (count > 0 || goesOn) && (
      <Button size="sm" variant="ghost" data-key={key} aria-disabled={!screen?.ready} className={cn(TAP, 'w-full')} onClick={() => screen?.press(key)}>
        {key === 'PageUp' ? 'Show earlier' : 'Show more'}{count > 0 && ` (${count})`}
      </Button>
    )
  return (
    <div className="px-2 pt-2 md:px-3" {...screen?.aim}>
      {screen?.problem && <p role="status" className="px-2 py-1.5 text-sm text-warning-foreground">{screen.problem}</p>}
      {more('PageUp', page.above, page.earlier)}
      {page.kind === 'loading' && (
        <p role="status" className="flex items-center gap-2 px-2 py-1.5 text-sm">
          <LoaderCircle className="h-4 w-4 shrink-0 text-muted-foreground motion-safe:animate-spin" />
          Waiting for the servers to answer. A slow one can take a while.
        </p>
      )}
      {page.kind === 'unread' && <p className="px-2 py-1.5 text-sm">Chat cannot read this page, so it is not shown here: it can have commands and addresses with secrets. Open Terminal to see it.</p>}
      {servers.map((s, i) => (
        <div key={s.line ?? `${s.name} ${i}`}>
          {s.group && s.group !== servers[i - 1]?.group && <p className="break-words px-2 pb-1 pt-2 text-[13px] text-muted-foreground [overflow-wrap:anywhere]">{s.group}</p>}
          <ServerRow server={s} screen={screen} />
        </div>
      ))}
      {facts.length > 0 && (
        <dl className="space-y-1.5 px-2 py-1.5 text-sm">
          {facts.map((f) => (
            <div key={f.name} className="gap-3 sm:flex">
              <dt className="shrink-0 text-muted-foreground sm:w-32">{f.name}</dt>
              <dd className="min-w-0 break-words [overflow-wrap:anywhere]">{f.value}</dd>
            </div>
          ))}
        </dl>
      )}
      {tools.map((t, i) => (
        <Row key={t.line ?? `${t.name} ${i}`} line={t.line} screen={screen}>
          <span className="min-w-0 flex-1 break-words [overflow-wrap:anywhere]">{t.name}</span>
          {t.note && <span className="shrink-0 text-[13px] text-muted-foreground">{t.note}</span>}
        </Row>
      ))}
      {more('PageDown', page.below)}
      {page.kind === 'sign-in' && <SignIn page={page} screen={screen} />}
      {notes.map((n) => <p key={n} className="whitespace-pre-wrap break-words px-2 py-1.5 text-sm [overflow-wrap:anywhere]">{n}</p>)}
      {page.cut && (page.kind === 'server' || page.kind === 'sign-in') && <p className="px-2 py-1.5 text-sm text-warning-foreground">The terminal is too small to show all of this page. The rest is only in Terminal.</p>}
      {actions.length > 0 && (
        <div className="space-y-2 px-2 pt-2">
          {actions.map((a) => {
            const asking = asks?.line === a.line
            return (
              <div key={a.line} className="flex flex-wrap items-center gap-x-3 gap-y-1">
                <Button size="sm" variant={asking ? 'destructive' : 'outline'} aria-disabled={!screen?.ready || isUnread(a) || (asking && !canConfirm)} className={TAP} onClick={() => act(a)}>
                  {asking ? `Yes, ${a.line.toLowerCase()}` : a.line}
                </Button>
                {asking && <Button size="sm" variant="ghost" className="min-tap-44" onClick={() => setAsks(null)}>Keep it</Button>}
                {a.reach && <span className="text-[13px] text-muted-foreground">{a.reach}</span>}
              </div>
            )
          })}
        </div>
      )}
      {!page.below && more('PageDown', 0, page.later)}
    </div>
  )
}

const TAP = 'min-tap-44 aria-disabled:cursor-default aria-disabled:opacity-45'
const ROW = 'flex min-h-11 w-full items-center gap-2.5 rounded-md px-2 py-2 text-left text-sm'

/** A row that opens something in the agent's menu. Without its line it only tells. */
function Row({ line, screen, children }: { line?: string; screen?: AgentDialog; children: ReactNode }) {
  if (!line) return <div className={ROW}>{children}</div>
  return (
    <button type="button" aria-disabled={!screen?.ready} onClick={() => screen?.choose({ line })} className={cn(ROW, 'hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring aria-disabled:cursor-default aria-disabled:opacity-60')}>
      {children}
      <ChevronRight className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
    </button>
  )
}

function ServerRow({ server: { name, state, note, line, tools }, screen }: { server: McpServer; screen?: AgentDialog }) {
  const { word, Icon, tone } = state ? STATES[state] : { word: '', Icon: CircleHelp, tone: 'text-muted-foreground' }
  const content = (
    <>
      <Icon className={cn('h-4 w-4 shrink-0', tone)} aria-hidden="true" />
      <span className="min-w-0 flex-1 break-words font-medium [overflow-wrap:anywhere]">{name}</span>
      <span className="max-w-[55%] text-right text-[13px] text-muted-foreground">
        <span className={tone}>{word}</span>
        {note && `${word && ' · '}${note}`}
      </span>
    </>
  )
  if (line) return <Row line={line} screen={screen}>{content}</Row>
  if (!tools?.length) return <div className={ROW}>{content}</div>
  return (
    <details className="group/tools">
      <summary className={cn(ROW, 'cursor-pointer list-none hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden')}>
        {content}
        <ChevronDown className="h-4 w-4 shrink-0 text-muted-foreground group-open/tools:rotate-180" aria-hidden="true" />
      </summary>
      <ul className="space-y-1 pb-2 pl-[34px] pr-2 text-sm">
        {tools.map((t) => <li key={t} className="break-words [overflow-wrap:anywhere]">{t}</li>)}
      </ul>
    </details>
  )
}

/** The sign-in ends at an address of the computer that the agent runs on. A browser elsewhere shows
 *  an error there, but the agent takes that address too. */
function SignIn({ page, screen }: { page: ServersPage; screen?: AgentDialog }) {
  const [address, setAddress] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!screen?.ready || !address.trim()) return
    screen.enter(address.trim())
    setAddress('')
  }
  if (!page.link) return page.cut ? null : <p role="status" className="px-2 py-1.5 text-sm">Waiting for the link to sign in…</p>
  return (
    <div className="space-y-3 px-2 py-1.5 text-sm">
      <p>The sign-in counts for all sessions on the computer that the agent runs on, and ends in a browser there. If you sign in on this device instead, the last page shows an error.{page.takes_address && ' Copy its address and enter it here.'}</p>
      <a href={page.link} target="_blank" rel="noopener noreferrer" className="min-tap-44 inline-flex h-9 items-center gap-2 rounded-md bg-primary px-3 font-medium text-primary-foreground hover:bg-primary/90 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
        Open the sign-in page
        <ExternalLink className="h-4 w-4" aria-hidden="true" />
      </a>
      {page.takes_address && (
        <form onSubmit={submit} className="flex flex-wrap gap-2">
          <input
            type="text"
            inputMode="url"
            autoComplete="off"
            autoCapitalize="off"
            spellCheck={false}
            aria-label="Address of the last page"
            placeholder="http://localhost…"
            value={address}
            onChange={(e) => setAddress(e.target.value)}
            className="h-11 min-w-0 flex-1 basis-48 rounded-md border border-input bg-background px-3 text-base outline-none focus-visible:ring-2 focus-visible:ring-ring md:pointer-fine:h-9 md:pointer-fine:text-sm"
          />
          <Button type="submit" size="sm" variant="outline" aria-disabled={!screen?.ready || !address.trim()} className={cn(TAP, 'h-11 md:pointer-fine:h-9')}>Finish sign-in</Button>
        </form>
      )}
    </div>
  )
}
