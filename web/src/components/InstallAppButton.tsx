import { Download } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { InstallPromptState } from '@/lib/useInstallPrompt'
import { Tip } from '@/components/ui/tip'

/** InstallAppButton is a row of the More sheet, and nothing at all where the browser installs no apps. */
export function InstallAppButton({ available, onInstall }: InstallPromptState) {
  if (!available) return null
  return (
    <div className="flex items-center justify-between gap-3 px-4 py-3">
      <span className="text-sm text-muted-foreground">Install app</span>
      <Tip label="Install SessionBay on this device">
        <Button
          variant="ghost"
          size="sm"
          className="min-tap-44 gap-1 text-xs text-muted-foreground hover:bg-secondary/50"
          onClick={onInstall}
          aria-label="Install app"
        >
          <Download className="h-4 w-4" />
          <span className="max-sm:sr-only">Install</span>
        </Button>
      </Tip>
    </div>
  )
}
