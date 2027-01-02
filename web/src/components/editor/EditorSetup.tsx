import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { LoaderCircle } from 'lucide-react'
import type { EditorJob } from '@/api/editor'
import { EditorUpdates } from './EditorUpdates'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import type { useEditorSetup } from '@/hooks/useEditorSetup'
import { useShell } from '@/routes/shellContext'

function Failure({ job }: { job: EditorJob }) {
  return (
    <div role="alert" className="space-y-2 text-destructive-text">
      <p className="break-words">
        VS Code could not be {job.action === 'update' ? `updated to ${job.version}` : job.action === 'install' ? 'installed' : 'removed'}: {job.error}
      </p>
      {job.steps.length > 0 && (
        <details>
          <summary className="cursor-pointer">Details</summary>
          <pre className="mt-1.5 max-h-60 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-muted px-3 py-2 font-mono text-[13px] text-foreground">{job.steps.join('\n')}</pre>
        </details>
      )}
    </div>
  )
}

/** Installs, repairs, updates and removes VS Code in the browser. It is Microsoft's program, so no
 *  version is installed before the user accepted its license here. */
export function EditorSetup({ editor, showUpdates = false }: { editor: ReturnType<typeof useEditorSetup>; showUpdates?: boolean }) {
  const { setup, failure, busy, install, uninstall } = editor
  // The editor's page is there once the shell has heard of the install too.
  const canOpen = useShell().healthz?.editor?.running === true
  const [isAccepted, setAccepted] = useState(false)
  const [isRemoving, setRemoving] = useState(false)
  const problem = failure && (
    <p role="alert" className="break-words text-destructive-text">
      {failure}
    </p>
  )
  if (!setup?.supported) return problem || null

  const { installed, running, version, offered, license, job } = setup
  if (job?.running) {
    return (
      <div role="status" className="space-y-1">
        <p className="flex items-center gap-2 font-medium">
          <LoaderCircle aria-hidden="true" className="h-4 w-4 shrink-0 animate-spin" />
          {job.action === 'update' ? `Updating VS Code to ${job.version}…` : job.action === 'install' ? 'Installing VS Code…' : 'Removing VS Code…'}
        </p>
        <p className="break-words text-muted-foreground">{job.steps.at(-1)}</p>
        <p className="text-muted-foreground">It goes on when you leave this page.</p>
      </div>
    )
  }

  const isOld = installed && (setup.pin_is_newer ?? version !== offered)
  const repairCurrent = installed && !isOld && version !== offered
  const isWell = installed && running && !isOld && !(job?.action === 'install' && job.error)
  return (
    <div className="space-y-3">
      {problem}
      {job?.error && <Failure job={job} />}
      {job?.action === 'update' && !job.error && (
        <p role="status">VS Code was updated to {job.version}.</p>
      )}
      {installed ? (
        <p>
          VS Code {version} is installed{running ? '' : ', but it does not run'}.{' '}
          {running && canOpen && (
            <Link to="/editor" className="font-medium underline underline-offset-2">
              Open the editor
            </Link>
          )}
        </p>
      ) : (
        <p className="text-muted-foreground">Edit the files of this machine in a page of SessionBay, in its colours. It is VS Code {offered}, a download from Microsoft, and runs as a service of its own.</p>
      )}
      {showUpdates && installed && setup.updates && (
        <EditorUpdates status={setup.updates} license={license} busy={busy} check={editor.check} update={editor.update} />
      )}
      {!isWell && !repairCurrent && !setup.accepted && (
        <div className="space-y-2">
          {installed && version !== offered && <p>This SessionBay comes with VS Code {offered}, whose license is asked for again.</p>}
          <p className="text-muted-foreground">
            VS Code Server is Microsoft’s program and no part of SessionBay. It may send data to Microsoft. Its license is for you alone: do not host it for others or share it with them.{' '}
            <a href={license} target="_blank" rel="noreferrer" className="font-medium text-foreground underline underline-offset-2">
              Read Microsoft’s license
            </a>
          </p>
          <label className="flex min-h-11 cursor-pointer items-center gap-3 font-medium">
            <Checkbox checked={isAccepted} disabled={busy} onCheckedChange={(on) => setAccepted(on === true)} />
            I accept the license of VS Code Server {offered}
          </label>
        </div>
      )}
      <div className="flex flex-wrap gap-2">
        {!isWell && (
          <Button
            disabled={busy || !(repairCurrent || setup.accepted || isAccepted)}
            onClick={() => {
              setAccepted(false)
              if (repairCurrent) void editor.repair(version)
              else void install(offered)
            }}
          >
            {isOld ? 'Update VS Code' : installed ? 'Repair VS Code' : 'Install VS Code'}
          </Button>
        )}
        {installed && !isRemoving && (
          <Button variant="outline" disabled={busy} onClick={() => setRemoving(true)}>
            Remove VS Code…
          </Button>
        )}
      </div>
      {installed && isRemoving && (
        <div className="space-y-2">
          <p>This ends the editor and what runs in its terminals. Its settings and extensions stay on this machine.</p>
          <div className="flex flex-wrap gap-2">
            <Button
              variant="destructive"
              disabled={busy}
              onClick={() => {
                setRemoving(false)
                void uninstall()
              }}
            >
              Remove
            </Button>
            <Button variant="ghost" onClick={() => setRemoving(false)}>
              Cancel
            </Button>
          </div>
        </div>
      )}
    </div>
  )
}
