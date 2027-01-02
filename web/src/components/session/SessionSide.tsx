import { lazy, Suspense } from 'react'
import { useAway } from '@/hooks/useAway'
import { OpenShell } from '@/components/OpenShell'
import { NewWindowButton } from '@/components/NewWindowButton'
import { editorElsewhere, editorPagePath, editorTarget } from '@/lib/editor'
import type { EditorChoice } from '@/hooks/useEditorFolder'
import { EditorFolderMenu } from './EditorFolderMenu'
import { Link } from '@tanstack/react-router'
import { Code, Copy, ExternalLink } from 'lucide-react'
import { getAbout } from '@/api/client'
import type { About, RelatedSession, Session } from '@/api/types'
import { ActivityFeed } from '@/components/ActivityFeed'
import { StateDot } from '@/components/StateDot'
import { Button, buttonVariants } from '@/components/ui/button'
import { usePolled } from '@/hooks/usePolled'
import { copyToast, writeClipboardText } from '@/lib/clipboard'
import { folderName } from '@/lib/folderName'
import { endWords } from '@/lib/happenings'
import { formatRelative } from '@/lib/relativeTime'
import { serverOf } from '@/lib/serverRef'
import { cn } from '@/lib/utils'
import { hasTasks } from '@/lib/navigation'
import { LOOKS, viewOf, waitFor } from '@/lib/sessionState'
import { useShell } from '@/routes/shellContext'
import { ChangesParts, Part, useChanges } from './Changes'
import { SessionPullPart } from './SessionPullPart'
import { Tip } from '@/components/ui/tip'

const ABOUT_EVERY_MS = 60_000

// Never read with tasks off.
const SessionTicket = lazy(() => import('@/components/tasks/SessionTicket').then((m) => ({ default: m.SessionTicket })))

interface SessionSideProps {
  session: Session
  /** Changes with the state of the session, to read what happened again. */
  stamp: string
  /** What the editor opens, and the choice of it. */
  editor?: EditorChoice
  /** Something here led to another session. */
  onLeave?: () => void
  /** Gets how many files are not committed. */
  onCount?: (files: number) => void
  /** There is room to read the diffs in here. */
  unfolds?: boolean
}

/** SessionSide is what there is to know beside the conversation: the folder and what changed in it,
 *  what happened to the session, and the sessions that belong with it. It reads only while it shows. */
export function SessionSide({ session, stamp, editor, onLeave, onCount, unfolds }: SessionSideProps) {
  const { id } = session
  const { healthz, snapshot } = useShell()
  // The boards are of this server: a session of another one only shows its ticket.
  const withTasks = hasTasks(healthz) && !serverOf(id)
  const changes = useChanges(id, stamp, onCount)
  const about = usePolled(id, stamp, ABOUT_EVERY_MS, () => getAbout(id))
  return (
    <div className="divide-y divide-border">
      <FolderPart session={session} editor={editor} />
      <SessionPullPart sessionId={id} />
      <ChangesParts sessionId={id} cwd={session.cwd} changes={changes} unfolds={unfolds} />
      {about.error && !about.data && <Problem>{about.error}</Problem>}
      {about.data && withTasks && (
        <Part title="Ticket">
          <Suspense fallback={null}>
            <SessionTicket session={session} ticket={about.data.ticket} project={about.data.project} stamp={String(snapshot?.tickets_updated_at)} onLinked={about.reload} onLeave={onLeave} />
          </Suspense>
        </Part>
      )}
      {about.data && <AboutParts about={withTasks ? { ...about.data, ticket: undefined } : about.data} onLeave={onLeave} />}
    </div>
  )
}

const Problem = ({ children }: { children: string }) => (
  <p role="alert" className="break-words px-4 py-3 text-xs text-destructive-text">
    {children}
  </p>
)

function FolderPart({ session, editor }: { session: Session; editor?: EditorChoice }) {
  const editorFolder = editor?.data?.folder
  const { healthz, toast } = useShell()
  const { cwd } = session
  // The editor here has only the folders of this machine.
  const hasEditor = healthz?.editor?.installed && !serverOf(session.id)
  const icon = 'h-8 w-8 shrink-0 p-0'
  const target = editorTarget(session, editorFolder)
  const elsewhere = hasEditor ? editorElsewhere(cwd, editorFolder) : undefined
  return (
    <section aria-label="Folder" className="space-y-1 px-4 py-3">
      <div className="flex items-center gap-1">
        <div className="min-w-0 flex-1">
          <h2 className="truncate text-[15px] font-semibold tracking-[-0.01em]">{folderName(cwd)}</h2>
          <p className="truncate font-mono text-xs text-muted-foreground" title={cwd}>
            {cwd}
          </p>
        </div>
        <Tip label="Copy the path">
          <Button variant="ghost" size="sm" className={icon} aria-label="Copy the path of the folder" onClick={async () => toast(copyToast(await writeClipboardText(cwd)))}>
            <Copy aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
        {hasEditor && (
          <Tip label={elsewhere ? `Open ${elsewhere} in VS Code` : 'Open in VS Code'}>
            <Link to="/editor" search={target} aria-label={elsewhere ? `Open ${elsewhere} in VS Code` : 'Open the folder in VS Code'} className={cn(buttonVariants({ variant: 'ghost', size: 'sm' }), icon)}>
              <Code aria-hidden="true" className="h-4 w-4" />
            </Link>
          </Tip>
        )}
        {hasEditor && editor && <EditorFolderMenu editor={editor} className="h-8" />}
        {hasEditor && <NewWindowButton label="Open editor in new window" path={editorPagePath(target.folder, target.session)} />}
      </div>
      <OpenShell folders={[cwd]} server={serverOf(session.id)} place="this folder" ticket_key={session.ticket_key} group={session.group_name} />
      {elsewhere && (
        <p className="truncate text-xs text-muted-foreground" title={editorFolder}>
          Editor opens {elsewhere}
        </p>
      )}
    </section>
  )
}

function AboutParts({ about: { timeline, ticket, parent, started_by: startedBy, helpers, same_work: sameWork, nearby }, onLeave }: { about: About; onLeave?: () => void }) {
  // An older server names only the one right above.
  const starters = startedBy ?? (parent ? [parent] : [])
  return (
    <>
      {ticket && (
        <Part title="Ticket">
          <div className="px-2 text-[13px]">
            {ticket.url ? (
              <a href={ticket.url} target="_blank" rel="noreferrer" className="inline-flex min-tap-44 max-w-full items-center gap-1.5 underline-offset-2 hover:underline">
                <TicketName ticket={ticket} />
                <ExternalLink aria-hidden="true" className="h-3 w-3 shrink-0 text-muted-foreground" />
              </a>
            ) : (
              <TicketName ticket={ticket} />
            )}
          </div>
        </Part>
      )}
      {timeline.length > 0 && (
        <Part title="Timeline">
          <ActivityFeed items={timeline} ofOne />
        </Part>
      )}
      {starters.length > 0 && <Related title="Started by" sessions={starters} onLeave={onLeave} />}
      {helpers.length > 0 && <Related title="Helpers" sessions={helpers} onLeave={onLeave} />}
      {sameWork.length > 0 && <Related title="Same ticket or epic" sessions={sameWork} onLeave={onLeave} />}
      {nearby.length > 0 && <Related title="Also in this folder" sessions={nearby} onLeave={onLeave} />}
    </>
  )
}

const TicketName = ({ ticket: { key, title } }: { ticket: NonNullable<About['ticket']> }) => (
  <span className="min-w-0 break-words">
    <span className="font-medium">{key}</span>
    {title && title !== key && ` ${title}`}
  </span>
)

function Related({ title, sessions, onLeave }: { title: string; sessions: RelatedSession[]; onLeave?: () => void }) {
  const { snapshot } = useShell()
  const isAway = useAway()
  return (
    <Part title={title}>
      <ul>
        {sessions.map((s) => {
          const over = s.state === 'dead'
          const now = snapshot?.sessions.find((one) => one.id === s.id)
          const { tone, label } = LOOKS[now ? viewOf(now, waitFor(snapshot, s.id), isAway(s.id)) : over ? 'ended' : isAway(s.id) ? 'away' : 'open']
          return (
            <li key={s.id}>
              <Link
                to="/sessions/$sessionId"
                params={{ sessionId: s.id }}
                onClick={onLeave}
                className="flex min-h-8 min-tap-44 items-center gap-2.5 rounded-lg px-2 text-[13px] hover:bg-foreground/[0.04] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                <StateDot tone={tone} label={label} />
                <span className="min-w-0 flex-1 truncate">{s.name}</span>
                <span className="shrink-0 text-xs text-muted-foreground">
                  {over && s.end ? `${endWords(s.end).toLowerCase()} ${formatRelative(s.end.at)}` : s.harness === 'shell' ? 'shell' : s.agent}
                </span>
              </Link>
            </li>
          )
        })}
      </ul>
    </Part>
  )
}
