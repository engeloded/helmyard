import { AppWindow } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { openInNewWindow, useNewWindows } from '@/lib/newWindow'
import { Tip } from '@/components/ui/tip'
import { useCanSplit } from '@/lib/workspace/useCanSplit'

interface NewWindowButtonProps {
  /** What it says, or is called where only the icon shows. */
  label: string
  /** The page to open; else the one in view. */
  path?: string
  look?: 'icon' | 'row' | 'word'
  /** Not where the page has a Split menu, which offers a window too. */
  unlessSplit?: boolean
}

/** NewWindowButton opens a page of the app in another window. */
export function NewWindowButton({ label, path, look = 'icon', unlessSplit = false }: NewWindowButtonProps) {
  const can = useNewWindows()
  const canSplit = useCanSplit()
  if (!can || (unlessSplit && canSplit)) return null
  const open = () => openInNewWindow(path ?? window.location.pathname + window.location.search)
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
