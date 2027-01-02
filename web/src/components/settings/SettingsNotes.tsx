import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { LoaderCircle, TerminalSquare } from 'lucide-react'
import type { ConfigField, ConfigFile, ConfigProblem } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Fold } from '@/components/Fold'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { Settings } from '@/hooks/useSettings'
import type { Power } from '@/lib/config/formPlan'
import { placeOf } from '@/lib/config/places'
import { titleOf } from '@/lib/config/sections'
import { plural } from '@/lib/plural'
import { cn } from '@/lib/utils'
import { YamlEditor } from './YamlEditor'

const Pane = ({ children, className, ...props }: { children: ReactNode; className?: string; role?: string }) => (
  <div {...props} className={cn('glass space-y-3 rounded-[1.375rem] p-4 text-sm', className)}>
    {children}
  </div>
)

/** What the user has to know where commands are set. */
export function CommandWarning() {
  return (
    <div role="note" className="flex gap-2.5 rounded-2xl border border-warning/60 px-4 py-2.5 text-xs">
      <TerminalSquare aria-hidden="true" className="h-4 w-4 shrink-0 text-warning-foreground" />
      <p>
        <strong className="font-semibold">These settings decide which commands run on this machine, as you.</strong>{' '}
        <span className="text-muted-foreground">Enter only what you trust, and never a key or a password itself.</span>
      </p>
    </div>
  )
}

/** Each problem leads to its line of the file, and to its place in the form where it has one. */
export function ProblemList({ problems, fields, onLine }: { problems: ConfigProblem[]; fields: ConfigField[]; onLine: (line?: number) => void }) {
  return (
    <div role="alert" className="rounded-2xl border border-destructive/50 bg-destructive/10 px-4 py-3 text-sm text-destructive-text">
      <p className="font-medium">{plural(problems.length, 'problem')} to solve before this can be saved</p>
      <ul className="mt-1 space-y-0.5">
        {problems.map((p, i) => {
          const section = placeOf(p.path, fields)
          return (
            <li key={i} className="break-words">
              {p.line ? (
                <button type="button" className="min-tap-44 mr-1.5 underline underline-offset-2" onClick={() => onLine(p.line)}>
                  Line {p.line}
                </button>
              ) : null}
              {p.path && <code className="font-mono text-[13px]">{p.path}: </code>}
              {p.reason}
              {section !== 'file' && (
                <Link to="/settings/$section" params={{ section }} hash={p.path} className="min-tap-44 ml-1.5 whitespace-nowrap underline underline-offset-2">
                  Go to {titleOf(section)}
                </Link>
              )}
            </li>
          )
        })}
      </ul>
    </div>
  )
}

/** Somebody else changed the file. Their text is shown before it can be replaced. */
export function ConflictNote({ theirs, onTheirs, onMine }: { theirs: ConfigFile; onTheirs: () => void; onMine: () => void }) {
  return (
    <Pane role="alert">
      <p>
        <strong className="font-semibold">The file was changed since you opened it, so nothing was saved.</strong> Your text is still here. Look at the file as it is now, then choose.
      </p>
      <Fold label="The file as it is now">{() => <YamlEditor text={theirs.text} problems={theirs.problems} readOnly />}</Fold>
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" onClick={onTheirs}>
          Take the file, drop my changes
        </Button>
        <Button variant="outline" onClick={onMine}>
          Keep my text
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">If you keep yours, the next save replaces the file. A copy of it stays beside it.</p>
    </Pane>
  )
}

export function WithheldNote({ file, mine, onReload }: { file: ConfigFile; mine: string; onReload: () => void }) {
  return (
    <Pane role="alert">
      <p className="font-semibold">The file is not shown here, and cannot be saved from here.</p>
      <p className="break-words">{file.withheld}.</p>
      <p className="text-muted-foreground">
        The file is <code className="break-all font-mono text-[13px] text-foreground">{file.path}</code>.
      </p>
      {mine && <Fold label="Your text, which was not saved">{() => <YamlEditor text={mine} problems={[]} readOnly />}</Fold>}
      <Button variant="outline" onClick={onReload}>
        Read the file again
      </Button>
    </Pane>
  )
}

/** The saved file is not yet what the daemon runs with. */
export function RestartNote({ file, restart, onApply }: { file: ConfigFile; restart: Settings['restart']; onApply: () => void }) {
  if (restart === 'waiting') {
    return (
      <Pane role="status">
        <p data-restarting className="flex items-center gap-2 font-medium">
          <LoaderCircle aria-hidden="true" className="h-4 w-4 animate-spin" />
          Helmyard restarts. This page goes on by itself. The sessions keep running.
        </p>
      </Pane>
    )
  }
  if (restart === 'late') {
    return (
      <Pane role="alert">
        <p className="font-semibold">Helmyard has not come back with the new settings.</p>
        <p className="text-muted-foreground">
          Look at it on the machine itself: <code className="break-all font-mono text-foreground">{file.restart.look ?? 'helmyard doctor'}</code>. The sessions keep running, and the old file is kept beside the new one.
        </p>
        <Button variant="outline" onClick={() => window.location.reload()}>
          Load the page again
        </Button>
      </Pane>
    )
  }
  if (!file.restart.needed || !file.valid) return null
  return (
    <Pane role="status" className="sticky top-0 z-20 border border-primary/50">
      <div className="flex flex-wrap items-center gap-3">
        <p className="min-w-0 flex-1 basis-64">
          <strong className="font-semibold">Saved, not applied yet.</strong> Helmyard still runs with other settings for{' '}
          <span className="font-mono text-[13px]">{file.changed.join(', ')}</span>.
          {file.restart.available ? ' A restart takes a few seconds, and the sessions keep running.' : ''}
        </p>
        {file.restart.available && <Button onClick={onApply}>Apply</Button>}
      </div>
      {!file.restart.available && file.restart.how && <p className="break-words text-muted-foreground">Restart it yourself: {file.restart.how}.</p>}
    </Pane>
  )
}

/** Before a save that changes what may run, it says what that is. */
export function PowerDialog({ powers, about = 'This changes what Helmyard runs as you, or who can reach it. After the next restart:', saveLabel, saving, onSave, onClose }: { powers: Power[]; about?: string; saveLabel: string; saving: boolean; onSave: () => void; onClose: () => void }) {
  return (
    <Dialog open onOpenChange={(open) => !open && !saving && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Save what may run?</DialogTitle>
          <DialogDescription>{about}</DialogDescription>
        </DialogHeader>
        <ul className="max-h-[50vh] space-y-2 overflow-y-auto text-sm">
          {powers.map(({ what, is }) => (
            <li key={what + is}>
              <span className="text-muted-foreground">{what}</span>
              <code className="mt-0.5 block whitespace-pre-wrap break-all rounded-lg bg-muted px-3 py-2 font-mono text-[13px]">{is}</code>
            </li>
          ))}
        </ul>
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={saving}>
            Cancel
          </Button>
          <Button onClick={onSave} disabled={saving}>
            {saving ? 'Saving…' : saveLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function LeaveDialog({ onLeave, onStay }: { onLeave: () => void; onStay: () => void }) {
  // Not closed by Back: it comes up in the middle of one, which the router takes back itself.
  return (
    <Dialog open backCloses={false} onOpenChange={(open) => !open && onStay()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Leave without saving?</DialogTitle>
          <DialogDescription>Your changes to the settings are lost.</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" onClick={onStay}>
            Stay
          </Button>
          <Button variant="destructive" onClick={onLeave}>
            Leave
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
