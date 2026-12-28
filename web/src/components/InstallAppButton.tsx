import { Download } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { InstallPromptState } from '@/lib/useInstallPrompt'
import { Tip } from '@/components/ui/tip'
import { cn } from '@/lib/utils'

// Presentation-only PWA install affordance. The install-prompt state (event
// listener, deferred prompt, dismissal tracking) lives in useInstallPrompt,
// called once in the shell so every render site shares one source of truth.
//
// variant="button" (default): renders the bare Button (or null) — used inline
//   among other header controls on desktop.
// variant="row": renders the full labeled Sheet row (label + Button), or null
//   for the ENTIRE row when install is unavailable. The mobile overflow Sheet
//   uses this so no empty wrapper or divider leaks when the browser does not
//   support PWA install (iOS Safari, desktop Firefox — the common mobile case).
interface InstallAppButtonProps extends InstallPromptState {
  variant?: 'button' | 'row'
}

export function InstallAppButton({ available, onInstall, variant = 'button' }: InstallAppButtonProps) {
  if (!available) return null

  const button = (
    <Tip label="Install Helmyard on this device">
      <Button
        variant="ghost"
        size="sm"
        className="min-tap-44 gap-1 text-xs text-muted-foreground hover:bg-secondary/50"
        onClick={onInstall}
        aria-label="Install app"
      >
        <Download className="h-4 w-4" />
        <span className={cn(variant === 'button' && 'max-lg:sr-only')}>Install</span>
      </Button>
    </Tip>
  )

  if (variant === 'row') {
    return (
      <div className="flex items-center justify-between gap-3 px-4 py-3">
        <span className="text-sm text-muted-foreground">Install app</span>
        {button}
      </div>
    )
  }

  return button
}
