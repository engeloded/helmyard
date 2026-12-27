import { SquareTerminal, Sparkles } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { Starter, useQuickStart } from '@/hooks/useQuickStart'
import { cn } from '@/lib/utils'

/** A button for each thing that one click can start in a folder. */
export function QuickStarts({ starters, folder, place, quick, large }: { starters: Starter[]; folder: string; place: string; quick: ReturnType<typeof useQuickStart>; large?: boolean }) {
  return (
    <div className="flex flex-wrap gap-1.5">
      {starters.map((starter) => {
        const Icon = starter.harness === 'shell' ? SquareTerminal : Sparkles
        const starting = quick.busy === `${starter.label} ${folder}`
        return (
          <Button
            key={starter.label}
            size="sm"
            variant={large && starter.harness !== 'shell' ? 'default' : 'outline'}
            className={cn('gap-1.5', large ? 'h-10 px-4' : 'h-8 px-3 text-xs')}
            aria-label={`Start ${starter.label} in ${place}`}
            title={starter.request.agent && starter.request.agent !== starter.harness ? `Agent ${starter.request.agent}` : undefined}
            disabled={quick.busy !== ''}
            onClick={() => void quick.start(starter, folder)}
          >
            <Icon aria-hidden="true" className={cn('h-3.5 w-3.5', starting && 'animate-pulse')} />
            {starting ? 'Starting…' : starter.label}
          </Button>
        )
      })}
    </div>
  )
}
