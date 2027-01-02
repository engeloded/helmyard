import { useState } from 'react'
import { Check, LoaderCircle } from 'lucide-react'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { CopyCommand } from '@/components/ui/copy-command'
import type { useTasksSetup } from '@/hooks/useTasksSetup'
import { joinCommand } from '@/lib/commandLine'
import { useShell } from '@/routes/shellContext'

/** Where the install of SessionBay Tasks is on a page, for links to it. */
export const ENGINE_CARD = 'sessionbay-tasks'

interface Props {
  engine: ReturnType<typeof useTasksSetup>
  /** They make the first boards of the projects that chose it. */
  commands?: string[]
  canRemove?: boolean
}

const AGENTS = [
  { name: 'Claude Code', add: ['claude', 'mcp', 'add', '--scope', 'user'] },
  { name: 'Codex', add: ['codex', 'mcp', 'add'] },
]

/** The commands that give an agent the boards as tools. Only the user runs them. */
function ConnectAgents({ program }: { program: string }) {
  const { toast } = useShell()
  return (
    <div className="space-y-2">
      <p className="text-muted-foreground">To connect an agent to the boards, run its command once in a terminal.</p>
      {AGENTS.map(({ name, add }) => (
        <div key={name} className="space-y-1">
          <p className="font-medium">{name}</p>
          <CopyCommand command={joinCommand([...add, 'sessionbay-tasks', '--', program, 'taskctl', 'mcp'])} label={`Copy the command for ${name}`} toast={toast} />
        </div>
      ))}
    </div>
  )
}

/** Installs, repairs and removes the engine of SessionBay Tasks, and says plainly what it lacks. */
export function EngineSetup({ engine, commands = [], canRemove = false }: Props) {
  const { setup, failure, isWorking, busy, look, install, uninstall } = engine
  const [isRemoving, setRemoving] = useState(false)
  const again = (
    <Button variant="outline" size="sm" className="text-foreground" disabled={busy} onClick={() => void look()}>
      Look again
    </Button>
  )
  const problem = failure && (
    <Alert variant="destructive" className="space-y-2">
      <p>{failure}</p>
      {!isWorking && again}
    </Alert>
  )
  if (!setup) return problem || <p className="text-muted-foreground">Looking for Python…</p>
  if (!setup.supported) return <Alert variant="destructive">SessionBay Tasks cannot be installed here.</Alert>
  if (isWorking) {
    return (
      <div role="status" className="space-y-1">
        <p className="flex items-center gap-2 font-medium">
          <LoaderCircle aria-hidden="true" className="h-4 w-4 shrink-0 animate-spin" />
          {setup.job?.action === 'uninstall' ? 'Removing SessionBay Tasks…' : 'Installing SessionBay Tasks…'}
        </p>
        <p className="break-words text-muted-foreground">{setup.job?.steps.at(-1)}</p>
      </div>
    )
  }
  const { usable, mcp, python, installed, job, used_by: usedBy } = setup
  const wasRemoval = job?.action === 'uninstall'
  return (
    <div className="space-y-3">
      {problem}
      {/* The missing Python says it better than the install that it stopped. */}
      {job?.error && !(setup.problem && !usable) && (
        <Alert variant={usable && !wasRemoval ? 'warning' : 'destructive'}>
          {wasRemoval ? 'SessionBay Tasks could not be removed' : usable ? 'The boards work, but agents cannot use them yet' : 'SessionBay Tasks could not be installed'}: {job.error}
        </Alert>
      )}
      {!usable && setup.problem && (
        <Alert variant="destructive" className="space-y-2">
          <p>{setup.problem}</p>
          {again}
        </Alert>
      )}
      {usable && (
        <>
          <p role="status" className="flex items-start gap-2">
            <Check aria-hidden="true" className="mt-0.5 h-4 w-4 shrink-0 text-primary" />
            SessionBay Tasks is installed, with Python {python}.
          </p>
          {mcp && <ConnectAgents program={setup.program} />}
          {commands.length > 0 && <p className="text-muted-foreground">A project that has no board yet gets one in a terminal, after the setup:</p>}
          {commands.map((command) => (
            <code key={command} className="block break-all rounded-lg bg-muted px-3 py-2 font-mono text-[13px]">
              {command}
            </code>
          ))}
        </>
      )}
      {!usable && !setup.problem && (
        <p className="text-muted-foreground">
          {installed ? 'The install is not complete. ' : ''}It runs with Python {python}, which is here. For agents it downloads the packages of its MCP server from PyPI, in fixed versions.
        </p>
      )}
      {(usable ? !mcp : !setup.problem) && (
        <Button variant={usable ? 'outline' : 'default'} disabled={busy} onClick={() => void install()}>
          {usable ? 'Install what agents need' : installed ? 'Repair SessionBay Tasks' : 'Install SessionBay Tasks'}
        </Button>
      )}
      {canRemove && installed && usedBy.length > 0 && <p className="break-words text-muted-foreground">Used by {usedBy.join(', ')}. To remove it, choose something else there first, and apply it.</p>}
      {canRemove && installed && usedBy.length === 0 && !isRemoving && (
        <Button variant="outline" disabled={busy} onClick={() => setRemoving(true)}>
          Remove SessionBay Tasks…
        </Button>
      )}
      {canRemove && installed && usedBy.length === 0 && isRemoving && (
        <div className="space-y-2">
          <p>This removes the program. Your boards and tickets stay on this machine.</p>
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
