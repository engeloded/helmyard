import { Globe } from 'lucide-react'
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger } from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { useShell } from '@/routes/shellContext'

export function BrowserRuntimeCard() {
  const { browser } = useShell()
  const runtime = browser?.runtime
  if (!browser || !runtime || (!runtime.supported && !runtime.installed)) return null

  const { installed, version, offered, job } = runtime
  const busy = browser.pending || job?.running === true
  const failure = browser.failure || job?.error
  const candidate = runtime.supported && offered && (!installed || version !== offered || !runtime.usable || runtime.reason) ? offered : undefined
  const install = !installed ? 'Install' : version === offered ? 'Repair' : 'Update'
  return (
    <section id="browser" aria-labelledby="browser-runtime-heading" className="space-y-3 rounded-2xl border border-border px-4 py-3">
      <div>
        <h3 id="browser-runtime-heading" className="flex items-center gap-2 text-sm font-medium">
          <Globe aria-hidden="true" className="size-4" /> Chromium for Browser
        </h3>
        <p className="mt-1 text-sm text-muted-foreground">
          Opens websites from this Helmyard machine in the desktop Browser pane.
          {installed && version && <> Installed version {version}.</>}
        </p>
      </div>
      {runtime.reason && <p className="break-words text-sm text-muted-foreground">{runtime.reason}</p>}
      {busy && <p role="status" className="text-sm text-muted-foreground">{job?.action === 'remove' ? 'Removing Chromium…' : 'Preparing Chromium…'}</p>}
      {failure && <p role="alert" className="break-words text-sm text-destructive">{failure}</p>}
      {(candidate || installed) && (
        <div className="flex flex-wrap gap-2">
          {candidate && (
            <Button type="button" size="sm" disabled={busy} onClick={() => void browser.install(candidate)}>
              {install} Chromium {candidate}
            </Button>
          )}
          {installed && (
            <AlertDialog>
              <AlertDialogTrigger asChild>
                <Button type="button" size="sm" variant="outline" disabled={busy}>Remove Chromium</Button>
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
    </section>
  )
}
