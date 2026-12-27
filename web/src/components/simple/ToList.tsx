import { useRouter } from '@tanstack/react-router'
import { ArrowLeft } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { useSessionSource } from '@/hooks/useSessionSource'
import { leaveLayers } from '@/lib/backLayers'
import { isWaiting } from '@/lib/sessionOrder'

/** ToList leads from a session to the list of them on a phone, wherever the session was opened from, and
 *  says how many others wait. */
export function ToList({ from }: { from: string }) {
  const router = useRouter()
  const { sessions } = useSessionSource()
  const waiting = sessions.filter((item) => item.ref !== from && isWaiting(item)).length
  const leave = () => {
    // Where the list is the screen before, this is a step back, so that no visit adds two.
    if (router.history.location.state.fromList) leaveLayers(() => router.history.back())
    else void router.navigate({ to: '/', replace: true })
  }
  return (
    <Tip label="All sessions">
      <Button variant="ghost" size="sm" className="min-tap-44 h-9 shrink-0 gap-1 px-2" aria-label={waiting > 0 ? `All sessions, ${waiting} waiting` : 'All sessions'} onClick={leave}>
        <ArrowLeft aria-hidden="true" className="h-4 w-4" />
        {waiting > 0 && (
          <span aria-hidden="true" className="grid h-5 min-w-5 place-items-center rounded-full bg-warning-soft px-1 text-xs font-semibold tabular-nums text-warning-foreground shadow-[inset_0_0_0_1px_hsl(var(--warning-border))]">
            {waiting}
          </span>
        )}
      </Button>
    </Tip>
  )
}
