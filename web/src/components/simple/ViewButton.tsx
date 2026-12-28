import { LayoutGrid, PanelLeft } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { passFocus } from '@/lib/passFocus'
import { viewChoice } from '@/lib/view'

/** ViewButton changes to the other view at once. The page, the session and what was typed stay. */
export function ViewButton({ side }: { side?: 'top' | 'right' }) {
  const isSimple = viewChoice.use() === 'simple'
  const label = `Switch to the ${isSimple ? 'full' : 'simple'} view`
  const Icon = isSimple ? LayoutGrid : PanelLeft
  return (
    <Tip label={label} side={side}>
      <Button
        variant="ghost"
        size="icon"
        className="min-tap-44 shrink-0 text-muted-foreground"
        aria-label={label}
        data-view-button
        onClick={() => {
          viewChoice.set(isSimple ? 'full' : 'simple')
          passFocus('[data-view-button]')
        }}
      >
        <Icon aria-hidden="true" className="h-5 w-5" />
      </Button>
    </Tip>
  )
}
