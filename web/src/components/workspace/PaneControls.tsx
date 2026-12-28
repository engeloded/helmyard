import { Maximize2, Minimize2, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { usePanePlace } from '@/hooks/usePane'
import type { Command } from '@/lib/workspace/shortcuts'
import { keysOf } from '@/lib/workspace/shortcuts'

interface Props {
  isEnlarged: boolean
  /** There are others beside it. */
  canEnlarge?: boolean
  onCommand: (command: Command) => void
  /** What closing says, where it needs saying. */
  closes?: string
}

/** PaneButtons enlarge and close a pane. */
export function PaneButtons({ isEnlarged, canEnlarge = true, onCommand, closes = 'Close' }: Props) {
  const enlarge = isEnlarged ? 'Back to the split' : 'Enlarge'
  const Icon = isEnlarged ? Minimize2 : Maximize2
  const look = 'h-8 w-8 shrink-0 p-0 text-muted-foreground'
  return (
    <span className="flex shrink-0 items-center">
      {canEnlarge && (
        <Tip label={`${enlarge} (${keysOf('Enter')})`}>
          <Button variant="ghost" size="sm" className={look} aria-label={enlarge} aria-pressed={isEnlarged} onClick={() => onCommand('enlarge')}>
            <Icon aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
      )}
      <Tip label={`${closes} (${keysOf('W')})`}>
        <Button variant="ghost" size="sm" className={look} aria-label="Close this pane" onClick={() => onCommand('close')}>
          <X aria-hidden="true" className="h-4 w-4" />
        </Button>
      </Tip>
    </span>
  )
}

/** The same in the pane itself, while it has others beside it. */
export function PaneControls({ closes, onCommand }: Pick<Props, 'closes' | 'onCommand'>) {
  const { many, enlarged } = usePanePlace()
  return many ? <PaneButtons isEnlarged={enlarged} onCommand={onCommand} closes={closes} /> : null
}
