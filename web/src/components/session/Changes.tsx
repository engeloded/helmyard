import { useRef, useState, type ReactNode } from 'react'
import { ArrowDown, ArrowUp, ChevronDown, GitBranch, RefreshCw } from 'lucide-react'
import { getFolderChanges } from '@/api/client'
import { APIError, type Repository, type Since } from '@/api/types'
import { showHidden } from '@/components/chat/showHidden'
import { Button } from '@/components/ui/button'
import { usePolled } from '@/hooks/usePolled'
import { folderName } from '@/lib/folderName'
import { plural } from '@/lib/plural'
import { formatElapsed, formatTime } from '@/lib/relativeTime'
import { cn } from '@/lib/utils'
import { ChangedFiles, Counts } from './ChangedFiles'
import { Tip } from '@/components/ui/tip'

/** An agent edits files all the time, and nothing tells when. */
const GIT_EVERY_MS = 15_000

const quiet = 'px-2 text-[13px] text-muted-foreground'

/** How many files changed, those included that are too many to be listed. */
const countOf = ({ files, more = 0 }: Repository) => files.length + more

/** useChanges reads what changed in the folder that the user looks at, at first the one where the
 *  agent changed a file last. `onCount` gets how many files there are that are not committed. */
export function useChanges(id: string, stamp: string, onCount?: (files: number) => void) {
  const [since, setSince] = useState<Since>('')
  const [folder, setFolder] = useState('')
  const [gone, setGone] = useState('')
  // They stay to choose from while another one is read.
  const [folders, setFolders] = useState<string[]>([])
  // Until the user does something here, it goes along with the agent from folder to folder.
  const held = useRef('')
  // Counts the folders that were gone, to begin anew.
  const [turn, setTurn] = useState(0)
  const [refreshes, setRefreshes] = useState(0)
  const [refreshing, setRefreshing] = useState(false)
  const wantsFresh = useRef(false)
  const wanted = useRef('')
  wanted.current = `${since} ${folder} ${turn}`
  const { data, error, reload } = usePolled(`${id} ${since} ${folder} ${turn}`, stamp, GIT_EVERY_MS, async () => {
    let asked = folder || held.current
    const asking = wanted.current
    const fresh = wantsFresh.current
    wantsFresh.current = false
    const offer = (next: string[]) => setFolders((last) => (last.join('\n') === next.join('\n') ? last : next))
    try {
      let next = await getFolderChanges(id, since, asked, fresh)
      if (wanted.current === asking && held.current && !folder && next.folder !== held.current) {
        // The user began to read in another folder before this answer came.
        asked = held.current
        next = await getFolderChanges(id, since, asked, fresh)
      }
      offer(next.folders)
      if (since === '' && next.repository) onCount?.(countOf(next.repository))
      return next
    } catch (failure) {
      if (failure instanceof APIError && failure.body.folders) offer(failure.body.folders)
      if (asked && wanted.current === asking && failure instanceof APIError && failure.body.reason === 'no_folder') {
        // It was removed meanwhile, as a worktree is. The others are still there.
        held.current = ''
        setGone(asked)
        setFolder('')
        setTurn((n) => n + 1)
      }
      throw failure
    } finally {
      if (fresh) {
        setRefreshing(false)
        setRefreshes((n) => n + 1)
      }
    }
  })
  const shown = data?.folder || folder || held.current
  const hold = () => {
    held.current = shown
  }
  return {
    data,
    error,
    since,
    setSince: (next: Since) => {
      hold()
      setSince(next)
    },
    shown,
    hold,
    folders,
    gone,
    choose: (next: string) => {
      setGone('')
      setFolder(next)
    },
    refreshes,
    refreshing,
    refresh: () => {
      wantsFresh.current = true
      setGone('')
      setRefreshing(true)
      reload()
    },
  }
}

export type Changes = ReturnType<typeof useChanges>

/** ChangesCount reads how many files are not committed while the panel, which reads that itself, is
 *  closed. It shows nothing. */
export function ChangesCount({ sessionId, stamp, onCount }: { sessionId: string; stamp: string; onCount: (files: number) => void }) {
  usePolled(sessionId, stamp, GIT_EVERY_MS, async () => {
    const { repository } = await getFolderChanges(sessionId, '', '', false)
    onCount(repository ? countOf(repository) : 0)
  })
  return null
}

export function Part({ title, aside, children }: { title: string; aside?: ReactNode; children: ReactNode }) {
  return (
    <section aria-label={title} className="px-2 py-3">
      <div className="mb-1 flex items-center gap-2 px-2 text-xs text-muted-foreground">
        <h2 className="font-medium">{title}</h2>
        {aside && <span className="ml-auto">{aside}</span>}
      </div>
      {children}
    </section>
  )
}

export function Branch({ repository: { branch, commit, upstream, ahead, behind } }: { repository: Repository }) {
  return (
    <p className="flex min-w-0 items-center gap-2 text-[13px]">
      <GitBranch aria-label="branch" className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
      <span className="min-w-0 truncate font-mono text-xs" title={branch}>
        {branch ?? (commit ? `no branch, at ${commit.slice(0, 7)}` : 'no commit yet')}
      </span>
      {(ahead > 0 || behind > 0) && (
        <span className="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground" title={`Compared with ${upstream}, as of the last fetch`}>
          {ahead > 0 && (
            <span className="flex items-center">
              <ArrowUp aria-label="ahead by" className="h-3 w-3" />
              {ahead}
            </span>
          )}
          {behind > 0 && (
            <span className="flex items-center">
              <ArrowDown aria-label="behind by" className="h-3 w-3" />
              {behind}
            </span>
          )}
        </span>
      )}
    </p>
  )
}

interface ChangesPartsProps {
  sessionId: string
  /** Where the session was started. */
  cwd: string
  changes: Changes
  /** There is room for the diffs under their files. */
  unfolds?: boolean
}

/** ChangesParts are what differs from git in one folder of the session, whoever changed it, and its
 *  last commits. */
export function ChangesParts({ sessionId, cwd, changes, unfolds }: ChangesPartsProps) {
  const { data, error, since, setSince, shown, hold, folders, gone, choose, refreshes } = changes
  const repository = data?.repository
  const { files = [], added, removed, commits = [], truncated, more } = repository ?? {}
  const count = repository ? countOf(repository) : 0
  const isUncounted = truncated && !more
  return (
    <>
      <Part title={count === 0 ? 'Changes' : `${count.toLocaleString()}${isUncounted ? '+' : ''} changed file${count === 1 ? '' : 's'}`} aside={<Aside changes={changes} added={added} removed={removed} />}>
        {(repository || folders.length > 0) && (
          <div className="space-y-2 pb-2">
            {folders.length > 1 && <FolderChoice folders={folders} value={shown} onChoose={choose} />}
            {folders.length <= 1 && shown && shown !== cwd && (
              <p className="truncate px-2 text-[13px]" title={shown}>
                <span className="text-muted-foreground">In </span>
                {nameFirst(shown)}
              </p>
            )}
            {repository && <div className="px-2"><Branch repository={repository} /></div>}
            <SinceSwitch since={since} onSince={setSince} />
          </div>
        )}
        {gone && <p role="status" className={cn(quiet, 'break-words pb-1')}>{showHidden(gone)} is no longer there.</p>}
        {error && (
          <p role="alert" className="break-words px-2 pb-1 text-[13px] text-destructive-text">
            {data ? `This is from before. Reading it again failed: ${error}` : error}
          </p>
        )}
        {!data && !error && <p role="status" className={quiet}>Asking git…</p>}
        {data && !repository && <p className={quiet}>No folder that this session works in has a git repository.</p>}
        {repository && <Compared repository={repository} since={since} />}
        {repository && files.length > 0 && (
          <ChangedFiles key={`${sessionId} ${since} ${shown}`} source={{ sessionId, since, folder: shown, refreshes }} files={files} unfolds={unfolds} onRead={hold} />
        )}
        {truncated && (
          <p className={cn(quiet, 'pt-1 text-xs')}>{more ? `${plural(more, 'file')} more changed than are listed here.` : 'Many more files changed than are listed here.'}</p>
        )}
        {data?.partial && <p className={cn(quiet, 'pt-1 text-xs')}>This conversation is very long. A folder that only its beginning names can be missing.</p>}
      </Part>
      {commits.length > 0 && <Commits commits={commits} />}
    </>
  )
}

function Aside({ changes: { refresh, refreshing }, added, removed }: { changes: Changes; added?: number; removed?: number }) {
  return (
    <span className="flex items-center gap-1">
      <Counts added={added} removed={removed} />
      <Tip label="Refresh">
        <Button size="sm" variant="ghost" className="min-tap-44 h-7 w-7 shrink-0 p-0" aria-label="Refresh the changes" disabled={refreshing} onClick={refresh}>
          <RefreshCw aria-hidden="true" className={cn('h-3.5 w-3.5', refreshing && 'animate-spin motion-reduce:animate-none')} />
        </Button>
      </Tip>
    </span>
  )
}

function Compared({ repository: { base, branch, files }, since }: { repository: Repository; since: Since }) {
  if (since === 'branch' && !base) return <p className={quiet}>Git knows no main branch here to compare with.</p>
  if (since === 'branch') {
    return <p className={cn(quiet, 'break-words')}>{files.length === 0 ? `Nothing differs from ${base}.` : `Since ${branch ?? 'this'} left ${base}, with what is not committed.`}</p>
  }
  return files.length === 0 ? <p className={quiet}>Nothing changed since the last commit.</p> : null
}

/** The end of a path tells folders apart, and a phone shows only its start. */
function nameFirst(path: string) {
  const name = folderName(path)
  const above = path.slice(0, path.length - name.length).replace(/\/$/, '')
  return showHidden(above ? `${name} · ${above}` : path)
}

function FolderChoice({ folders, value, onChoose }: { folders: string[]; value: string; onChoose: (folder: string) => void }) {
  const known = folders.includes(value) || !value ? folders : [value, ...folders]
  return (
    <div className="relative mx-2">
      {/* WebKit would draw its own list light on a dark page. */}
      <select
        value={value}
        onChange={(e) => onChoose(e.target.value)}
        aria-label="Folder of the changes"
        className="h-9 w-full min-tap-44 appearance-none truncate rounded-lg border border-input bg-card pl-2.5 pr-8 text-[13px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:text-base"
      >
        {!value && <option value="" disabled>Choose a folder</option>}
        {known.map((path) => (
          <option key={path} value={path}>{nameFirst(path)}</option>
        ))}
      </select>
      <ChevronDown aria-hidden="true" className="pointer-events-none absolute right-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
    </div>
  )
}

const COMPARE: { since: Since; word: string }[] = [
  { since: '', word: 'Uncommitted' },
  { since: 'branch', word: 'Branch' },
]

function SinceSwitch({ since, onSince }: { since: Since; onSince: (since: Since) => void }) {
  return (
    <div role="group" aria-label="Compared with" className="flex gap-1 px-1">
      {COMPARE.map((one) => (
        <button
          key={one.word}
          type="button"
          aria-pressed={since === one.since}
          onClick={() => onSince(one.since)}
          className={cn(
            'min-h-8 min-tap-44 rounded-full px-3 text-xs font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
            since === one.since ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
          )}
        >
          {one.word}
        </button>
      ))}
    </div>
  )
}

function Commits({ commits }: { commits: Repository['commits'] }) {
  return (
    <Part title="Last commits">
      <ul>
        {commits.map(({ id, subject, at }) => (
          <li key={id} className="flex items-baseline gap-2 px-2 py-1 text-[13px]">
            <span className="shrink-0 font-mono text-xs text-muted-foreground">{id.slice(0, 7)}</span>
            <span className="min-w-0 flex-1 truncate" title={subject}>
              {subject}
            </span>
            <span className="shrink-0 text-xs tabular-nums text-muted-foreground" title={formatTime(at)}>
              {formatElapsed(at)}
            </span>
          </li>
        ))}
      </ul>
    </Part>
  )
}
