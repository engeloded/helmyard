import { AppWindow } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { openInNewWindow, useNewWindows } from '@/lib/newWindow'
import { Tip } from '@/components/ui/tip'
import { useLabel } from '@/lib/keys/store'
import { useCanSplit } from '@/lib/workspace/useCanSplit'

interface NewWindowButtonProps {
  /** What it says, or is called where only the icon shows. */
  label: string
  /** The page to open; else the one in view. */
  path?: string
  look?: 'icon' | 'row' | 'word' | 'sidebar'
}

/** NewWindowButton opens a page of the app in another window. */
export function NewWindowButton({ label, path, look = 'icon' }: NewWindowButtonProps) {
  const can = useNewWindows()
  const canSplit = useCanSplit()
  const withKeys = useLabel()
  // The sidebar's is where tabs are: a phone held sideways is wide, and still shows one window.
  if (!can || (look === 'sidebar' && !canSplit)) return null
  const open = () => openInNewWindow(path ?? window.location.pathname + window.location.search)
  // Beside New session, in the row of the sidebar's actions.
  if (look === 'sidebar') {
    return (
      <Tip label={withKeys(label, 'new window')}>
        <Button variant="outline" size="icon" className="shrink-0" aria-label={label} onClick={open}>
          <AppWindow aria-hidden="true" className="h-4 w-4" />
        </Button>
      </Tip>
    )
  }
  if (look === 'word') {
    return (
      <Button variant="ghost" size="sm" className="min-tap-44 h-7 px-2 text-xs" onClick={open}>
        {label}
      </Button>
    )
  }
  const button = (
    <Tip label={label}>
      <Button variant="ghost" size="icon" className="min-tap-44 text-muted-foreground" aria-label={label} onClick={open}>
        <AppWindow aria-hidden="true" className="h-5 w-5" />
      </Button>
    </Tip>
  )
  if (look === 'icon') return button
  return (
    <div className="flex items-center justify-between gap-3 px-4 py-3">
      <span className="text-sm text-muted-foreground">{label}</span>
      {button}
    </div>
  )
}
