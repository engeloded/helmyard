import type { BrowserRuntime } from '@/api/browser'
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger } from '@/components/ui/alert-dialog'
import { CopyCommand } from '@/components/ui/copy-command'
import { Button } from '@/components/ui/button'
import { useShell } from '@/routes/shellContext'

const graphicsLabels: Record<NonNullable<BrowserRuntime['graphics']>, string> = {
  hardware: 'Hardware acceleration',
  software: 'Software rendering',
  mixed: 'Hardware and software rendering',
  unknown: 'Unknown',
}

const graphicsSetupMessages: Record<Exclude<BrowserRuntime['graphicsSetup'], undefined | 'restart_required'>, string> = {
  driver: 'The host is missing the Mesa Vulkan driver.',
  access: 'The SessionBay service cannot access the host GPU.',
  driver_and_access: 'The host is missing the Mesa Vulkan driver and the SessionBay service cannot access the GPU.',
}

export function BrowserRuntimeCard() {
  const { browser, toast } = useShell()
  const runtime = browser?.runtime
  if (!browser || !runtime || (!runtime.supported && !runtime.installed)) return null

  const { installed, version, offered, job } = runtime
  const graphics = runtime.graphics ?? 'unknown'
  const busy = browser.pending || job?.running === true
  const failure = browser.failure || job?.error
  const candidate = runtime.supported && offered && (!installed || version !== offered || !runtime.usable || runtime.reason) ? offered : undefined
  const install = !installed ? 'Install' : version === offered ? 'Repair' : 'Update'
  return (
    <section id="browser" aria-labelledby="browser-runtime-heading">
      <h3 id="browser-runtime-heading" className="mb-1.5 px-1.5 text-sm font-medium text-muted-foreground">
        Chromium for Browser
      </h3>
      <div className="glass space-y-3 rounded-[1.375rem] p-4 text-sm">
        <p className="text-muted-foreground">
          Opens websites from this SessionBay machine in the desktop Browser pane.
          {installed && version && <> Installed version {version}.</>}
        </p>
        {installed && runtime.usable && <p className="text-muted-foreground">Graphics: {graphicsLabels[graphics]}.</p>}
        {installed && runtime.usable && graphics === 'unknown' && (
          <p className="text-muted-foreground">Open a Browser pane to check how Chromium is rendering.</p>
        )}
        {runtime.graphicsSetup === 'restart_required' && (
          <div className="space-y-2 rounded-xl border border-input bg-background/40 p-3">
            <p className="font-medium">GPU setup is complete</p>
            <p className="text-muted-foreground">
              Reboot the SessionBay host when convenient to apply GPU access. Chromium can use software rendering until then.
            </p>
          </div>
        )}
        {runtime.graphicsSetup && runtime.graphicsSetup !== 'restart_required' && (
          <div className="space-y-2 rounded-xl border border-input bg-background/40 p-3">
            <p className="font-medium">Optional GPU setup</p>
            <p className="text-muted-foreground">{graphicsSetupMessages[runtime.graphicsSetup]} Chromium can browse using software rendering.</p>
            <p className="text-muted-foreground">Run this on the SessionBay host to review the setup changes:</p>
            <CopyCommand command="sessionbay browser setup" toast={toast} />
          </div>
        )}
        {runtime.reason && <p className="break-words text-sm text-muted-foreground">{runtime.reason}</p>}
        {busy && <p role="status" className="text-sm text-muted-foreground">{job?.action === 'remove' ? 'Removing Chromium…' : 'Preparing Chromium…'}</p>}
        {failure && <p role="alert" className="break-words text-sm text-destructive-text">{failure}</p>}
        {(candidate || installed) && (
          <div className="flex flex-wrap gap-2">
            {candidate && (
              <Button type="button" className="min-tap-44" disabled={busy} onClick={() => void browser.install(candidate)}>
                {install} Chromium {candidate}
              </Button>
            )}
            {installed && (
              <AlertDialog>
                <AlertDialogTrigger asChild>
                  <Button type="button" className="min-tap-44" variant="outline" disabled={busy}>Remove Chromium</Button>
                </AlertDialogTrigger>
                <AlertDialogContent>
                  <AlertDialogHeader>
                    <AlertDialogTitle>Remove Chromium?</AlertDialogTitle>
                    <AlertDialogDescription>Browser will be unavailable until Chromium is installed again.</AlertDialogDescription>
                  </AlertDialogHeader>
                  <AlertDialogFooter>
                    <AlertDialogCancel>Cancel</AlertDialogCancel>
                    <AlertDialogAction onClick={() => void browser.remove()}>Remove Chromium</AlertDialogAction>
                  </AlertDialogFooter>
                </AlertDialogContent>
              </AlertDialog>
            )}
          </div>
        )}
      </div>
    </section>
  )
}
