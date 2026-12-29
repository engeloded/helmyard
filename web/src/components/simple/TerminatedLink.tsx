import { Link } from '@tanstack/react-router'
import { Archive } from 'lucide-react'
import { buttonVariants } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { cn } from '@/lib/utils'

export function TerminatedLink({ server, iconOnly = false }: { server?: string | null; iconOnly?: boolean }) {
  return (
    <Tip label={iconOnly ? 'Terminated sessions' : undefined} side="right">
      <Link
        to="/history"
        search={{ show: 'ended', ...(server != null && { server }) }}
        aria-label={iconOnly ? 'Terminated' : undefined}
        className={cn(buttonVariants({ variant: 'ghost', size: iconOnly ? 'icon' : 'sm' }), 'min-tap-44 gap-2 text-muted-foreground')}
      >
        <Archive aria-hidden="true" className="size-4 shrink-0" />
        {!iconOnly && 'Terminated'}
      </Link>
    </Tip>
  )
}
