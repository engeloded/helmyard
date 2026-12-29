import { AGENT_HOOKS } from '@/lib/config/sections'
import { useEffect, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { Play } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { getAgents } from '@/api/client'
import type { Harness, Healthz } from '@/api/types'

/** The harnesses that the configured agents use and whose hooks are missing. */
function useUnhooked(healthz: Healthz | null): Harness[] {
  const [used, setUsed] = useState<Harness[]>([])
  useEffect(() => {
    let left = false
    getAgents().then(
      (agents) => !left && setUsed([...new Set(agents.items.map((a) => a.harness))]),
      () => {}, // the warning is all that is lost
    )
    return () => {
      left = true
    }
  }, [])
  return used.filter((harness) => healthz?.hooks?.[harness] === false)
}

/** What stands in the place of the live sessions while nothing runs. */
export function LiveEmpty({ healthz, onLaunch }: { healthz: Healthz | null; onLaunch: () => void }) {
  const unhooked = useUnhooked(healthz)
  return (
    <div className="glass flex flex-col items-center gap-3 rounded-[1.375rem] px-4 py-8 text-center text-sm text-muted-foreground">
      <p>No session is running. Start one to work with an agent in its terminal.</p>
      <Button variant="outline" className="min-tap-44" onClick={onLaunch}>
        <Play aria-hidden="true" className="mr-2 h-4 w-4" />
        Start a session
      </Button>
      {unhooked.length > 0 && (
        <p className="max-w-prose text-warning-foreground">
          The hooks of {unhooked.join(' and ')} are not installed, so the app cannot tell when a session needs you. Install them in the{' '}
          <Link to="/settings/$section" params={{ section: 'agents' }} hash={AGENT_HOOKS} className="text-foreground underline underline-offset-2">
            Settings
          </Link>
          .
        </p>
      )}
    </div>
  )
}
