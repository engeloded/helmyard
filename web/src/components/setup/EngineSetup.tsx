import { Check, LoaderCircle } from 'lucide-react'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import type { useTasksSetup } from '@/hooks/useTasksSetup'

/** Installs the engine of Helmyard Tasks, and says plainly what it lacks. commands make the first boards. */
export function EngineSetup({ engine, commands }: { engine: ReturnType<typeof useTasksSetup>; commands: string[] }) {
  const { setup, failure, isWorking, busy, look, install } = engine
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
  if (!setup.supported) return <Alert variant="destructive">Helmyard Tasks cannot be installed here.</Alert>
  if (isWorking) {
    return (
      <div role="status" className="space-y-1">
        <p className="flex items-center gap-2 font-medium">
          <LoaderCircle aria-hidden="true" className="h-4 w-4 shrink-0 animate-spin" />
          Installing Helmyard Tasks…
        </p>
        <p className="break-words text-muted-foreground">{setup.job?.steps.at(-1)}</p>
      </div>
    )
  }
  const { usable, mcp, python, installed, job } = setup
  return (
    <div className="space-y-3">
      {problem}
      {/* The missing Python says it better than the install that it stopped. */}
      {job?.error && !(setup.problem && !usable) && (
        <Alert variant={usable ? 'warning' : 'destructive'}>
          {usable ? 'The boards work, but agents cannot use them yet' : 'Helmyard Tasks could not be installed'}: {job.error}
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
            Helmyard Tasks is installed, with Python {python}.
          </p>
          <p className="text-muted-foreground">A project that has no board yet gets one in a terminal, after the setup:</p>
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
          {usable ? 'Install what agents need' : installed ? 'Repair Helmyard Tasks' : 'Install Helmyard Tasks'}
        </Button>
      )}
    </div>
  )
}
