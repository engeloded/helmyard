import { keepSession } from '@/api/client'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import type { Session } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'
import { cn } from '@/lib/utils'
import { useShell } from '@/routes/shellContext'

const TITLE = 'Stops by itself once its work is finished and it was idle for 10 minutes. It stays in the history.'

/** Says of a session that has not ended that it will be stopped by itself. */
export function TemporaryBadge({ session, className }: { session: Pick<Session, 'temporary' | 'state'>; className?: string }) {
  if (!session.temporary || session.state === 'dead') return null
  return (
    <Badge variant="muted" className={cn('font-normal', className)} title={TITLE}>
      Temporary
    </Badge>
  )
}

/** Makes a temporary session one that stays. */
export function KeepButton({ id, onKept }: { id: string; onKept: () => void }) {
  const { toast } = useShell()
  const keep = () => {
    void keepSession(id).then(onKept).catch((error: unknown) => {
      toast({ title: 'Could not keep the session', description: errorMessage(error), variant: 'destructive' })
    })
  }
  return (
    <Button size="sm" variant="ghost" className="min-tap-44 h-8 px-3 text-xs" onClick={keep} aria-label="Keep this session" title="Do not stop it by itself">
      Keep
    </Button>
  )
}
