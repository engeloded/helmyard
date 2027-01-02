import { useId, useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { Folder, GitBranch, Search } from 'lucide-react'
import { AgentModelSelect, OWN_CHOICE, type ModelChoice } from '@/components/AgentModelSelect'
import { DialogError } from '@/components/DialogError'
import { Marked } from '@/components/Marked'
import { ServerSelect } from '@/components/ServerSelect'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { resumeConversation } from '@/api/client'
import type { Conversation, Harness, PermissionMode } from '@/api/types'
import { useAgentsOf } from '@/hooks/useAgentsOf'
import { useConversations } from '@/hooks/useConversations'
import { useDialogAction } from '@/hooks/useDialogAction'
import { HARNESS_NAMES } from '@/hooks/useQuickStart'
import { folderName } from '@/lib/folderName'
import { formatRelative, formatTime } from '@/lib/relativeTime'
import { SEARCH_MAX_LENGTH } from '@/lib/sessionsSearch'
import { modeFor, modesOf, modeWords } from '@/lib/permissionModes'
import { cn } from '@/lib/utils'
import { useShell } from '@/routes/shellContext'

const PAGE = 30
/** The most that the daemon gives. */
const MOST = 100

const selectClass =
  'min-tap-44 h-9 rounded-full border border-input bg-card/80 px-3 text-base outline-none md:text-sm focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50'

/** ResumePicker finds a past conversation of Claude or Codex on this machine, also one that SessionBay
 *  never started, and goes on with it as a session. */
export function ResumePicker({ onClose }: { onClose: () => void }) {
  const navigate = useNavigate()
  const { servers = [] } = useShell()
  const [server, setServer] = useState('')
  const { agents, error: agentsError } = useAgentsOf(server)
  const [ownAgent, setOwnAgent] = useState<string | null>(null)
  const [ownMode, setOwnMode] = useState<PermissionMode | null>(null)
  const [ownModel, setOwnModel] = useState<(ModelChoice & { agent: string }) | null>(null)
  const [query, setQuery] = useState('')
  const [limit, setLimit] = useState(PAGE)
  const [chosen, setChosen] = useState('')
  const modeId = useId()
  const agentId = useId()
  const { pending, error, run, onOpenChange } = useDialogAction(onClose)

  const items = agents ? [...agents.items].sort((a, b) => Number(b.name === agents.default) - Number(a.name === agents.default)) : []
  const agent = items.find((a) => a.name === ownAgent) ?? items[0]
  const programs = (['claude', 'codex'] as Harness[]).filter((harness) => items.some((a) => a.harness === harness))
  const alike = items.filter((a) => a.harness === agent?.harness)
  const { model, effort } = ownModel && ownModel.agent === agent?.name ? ownModel : OWN_CHOICE
  const words = query.trim()
  const { list, error: searchError, searching } = useConversations(agent?.name, words, limit, server)
  const mode = modeFor(agent?.harness, ownMode ?? agents?.permission_mode ?? 'ask')

  const machine = servers.find(({ key }) => key === server)?.name ?? 'this machine'

  const resume = (one: Conversation) => {
    const open = (sessionId: string) => {
      onClose()
      void navigate({ to: '/sessions/$sessionId', params: { sessionId } })
    }
    if (one.session?.live) return open(one.session.id)
    setChosen(one.id)
    void run(async () => {
      const { session } = await resumeConversation(one.id, { agent: agent.name, by_user: true, ...(model && { model }), ...(effort && { effort }), ...(ownMode && { permission_mode: mode }) }, server)
      open(session.id)
    })
  }

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent className="flex h-[92dvh] flex-col gap-3 md:h-[min(46rem,88vh)] md:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Resume a conversation</DialogTitle>
          <DialogDescription>{`Any past one on ${machine}, also those that SessionBay did not start.`}</DialogDescription>
        </DialogHeader>

        <div className="flex flex-wrap items-center gap-2">
          {servers.length > 0 && (
            <ServerSelect
              className={cn(selectClass, 'max-w-full')}
              value={server}
              disabled={pending}
              onChoose={(next) => {
                setServer(next)
                setOwnAgent(null)
                setOwnModel(null)
                setOwnMode(null)
                setLimit(PAGE)
              }}
            />
          )}
          {programs.length > 0 && (
            <div role="group" aria-label="Whose conversations" className="flex rounded-full border border-input bg-card/80 p-0.5">
              {programs.map((harness) => (
                <button
                  key={harness}
                  type="button"
                  aria-pressed={agent?.harness === harness}
                  disabled={pending}
                  onClick={() => {
                    setOwnAgent(items.find((a) => a.harness === harness)!.name)
                    setOwnModel(null)
                    setLimit(PAGE)
                  }}
                  className={cn(
                    'min-tap-44 h-8 rounded-full px-4 text-sm font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                    agent?.harness === harness ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  {HARNESS_NAMES[harness]}
                </button>
              ))}
            </div>
          )}
          {alike.length > 1 && (
            <>
              <label htmlFor={agentId} className="sr-only">
                Agent
              </label>
              <select id={agentId} className={selectClass} value={agent.name} disabled={pending} onChange={(e) => {
                setOwnAgent(e.target.value)
                setOwnModel(null)
              }}>
                {alike.map((a) => (
                  <option key={a.name}>{a.name}</option>
                ))}
              </select>
            </>
          )}
          {agent && (
            <>
              <label htmlFor={modeId} className="sr-only">
                Permission mode
              </label>
              <select
                id={modeId}
                className={cn(selectClass, 'ml-auto')}
                title="For a new session. One that is resumed keeps its own."
                value={mode}
                disabled={pending}
                onChange={(e) => setOwnMode(e.target.value as PermissionMode)}
              >
                {modesOf(agent.harness).map((m) => (
                  <option key={m} value={m}>{modeWords(agent.harness, m).name}</option>
                ))}
              </select>
            </>
          )}
        </div>
        {agent && (
          <div title="A session that SessionBay resumes keeps its model and effort unless you choose others.">
            <AgentModelSelect className={cn(selectClass, 'w-full')} agent={agent} server={server} value={{ model, effort }} disabled={pending} onSet={(next) => setOwnModel({ agent: agent.name, ...next })} />
          </div>
        )}
        {mode === 'yolo' && (
          <p role="alert" className="text-sm text-warning-foreground">
            {modeWords(agent?.harness, mode).about}
          </p>
        )}

        <label className="relative block shrink-0">
          <Search aria-hidden="true" className="absolute left-4 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <input
            type="search"
            autoFocus
            aria-label="Search conversations"
            placeholder="Words, folder, branch or id"
            className="h-11 w-full rounded-full border border-input bg-background pl-11 pr-4 text-base outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring md:text-sm"
            value={query}
            maxLength={SEARCH_MAX_LENGTH}
            onChange={(e) => {
              setQuery(e.target.value)
              setLimit(PAGE)
            }}
          />
        </label>

        <DialogError title="The agents could not be loaded" error={agentsError} />
        <DialogError title="The conversations could not be read" error={searchError} />
        <DialogError title="Not resumed" error={error} />

        <div className="-mx-2 min-h-0 flex-1 overflow-y-auto overscroll-contain px-2" aria-busy={searching}>
          {agents && !agent && <p className="py-8 text-center text-sm text-muted-foreground">{`No agent is found on ${machine}. Install Claude Code or Codex.`}</p>}
          {list && list.items.length > 0 && (
            <ul aria-label="Conversations" className="divide-y divide-border">
              {list.items.map((one) => (
                <ConversationRow key={one.id} one={one} harness={agent?.harness} chosen={ownMode && mode} query={words} busy={pending} starting={pending && chosen === one.id} onResume={() => resume(one)} />
              ))}
            </ul>
          )}
          <p role="status" className={cn('py-3 text-center text-sm text-muted-foreground', !searching && list?.items.length !== 0 && 'sr-only')}>
            {searching ? 'Looking through the conversations…' : list?.items.length === 0 ? (words ? 'No conversation matches.' : 'There are no conversations yet.') : `${list?.items.length ?? 0} shown`}
          </p>
          {list?.more && !searching && limit < MOST && (
            <Button variant="ghost" size="sm" className="min-tap-44 w-full text-muted-foreground" onClick={() => setLimit(MOST)}>
              Show more
            </Button>
          )}
          {list?.more && limit >= MOST && <p className="pb-3 text-center text-xs text-muted-foreground">There are more. Search for words to find them.</p>}
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** Why a conversation cannot be resumed here, '' when it can. `chosen` is the mode that the user asked for. */
function obstacle(one: Conversation, harness: Harness | undefined, chosen: PermissionMode | null): string {
  if (one.session?.live) return ''
  if (one.open_elsewhere) return 'Open in another terminal. Close it there first.'
  if (one.folder_gone) return 'Its folder is gone.'
  const keeps = one.session?.keeps_mode
  return keeps && chosen && keeps !== chosen ? `Its session keeps the mode ${modeWords(harness, keeps).name}. Choose that one to resume it.` : ''
}

function ConversationRow({ one, harness, chosen, query, busy, starting, onResume }: { one: Conversation; harness: Harness | undefined; chosen: PermissionMode | null; query: string; busy: boolean; starting: boolean; onResume: () => void }) {
  const why = obstacle(one, harness, chosen)
  const keeps = one.session?.keeps_mode
  const name = one.title || one.first || one.last || one.id
  const live = one.session?.live
  return (
    <li data-conversation={one.id}>
      <button
        type="button"
        disabled={busy || why !== ''}
        onClick={onResume}
        className="w-full space-y-1 rounded-xl px-3 py-3 text-left text-sm outline-none enabled:hover:bg-accent focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring disabled:cursor-not-allowed"
      >
        <span className="flex items-baseline gap-3">
          <span className={cn('line-clamp-2 min-w-0 flex-1 break-words font-medium', why && 'text-muted-foreground')}>
            <Marked text={name} query={query} />
          </span>
          <span className="shrink-0 text-xs text-muted-foreground" title={formatTime(one.updated_at)}>
            {starting ? 'Resuming…' : formatRelative(one.updated_at)}
          </span>
        </span>
        {one.title && one.first && <Said what="First" text={one.first} query={query} />}
        {one.last && name !== one.last && <Said what="Last" text={one.last} query={query} />}
        <span className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
          <span className="inline-flex min-w-0 max-w-full items-center gap-1" title={one.cwd}>
            <Folder aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />
            <span className="truncate">
              <Marked text={query ? one.cwd : folderName(one.cwd)} query={query} />
            </span>
          </span>
          {one.branch && (
            <span className="inline-flex min-w-0 max-w-full items-center gap-1">
              <GitBranch aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />
              <span className="truncate">
                <Marked text={one.branch} query={query} />
              </span>
            </span>
          )}
          {live && <span className="text-foreground">Live in SessionBay: opens it</span>}
          {!live && !why && keeps && (
            <span className={cn(keeps === 'yolo' && 'text-warning-foreground')}>
              {`Resumes with ${modeWords(harness, keeps).name}${keeps === 'yolo' ? ': runs commands and changes files without asking' : ''}`}
            </span>
          )}
          {why && <span className="text-warning-foreground">{why}</span>}
        </span>
      </button>
    </li>
  )
}

const Said = ({ what, text, query }: { what: string; text: string; query: string }) => (
  <span className="line-clamp-1 break-words text-muted-foreground">
    {what}: <Marked text={text} query={query} />
  </span>
)
