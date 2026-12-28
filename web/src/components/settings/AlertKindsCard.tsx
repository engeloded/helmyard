import type { Healthz } from '@/api/types'
import { AlertSwitches } from '@/components/advanced/AlertSwitches'
import { useAlertSwitches } from '@/hooks/useAlertSwitches'

/** The kinds of alert in the Settings. They are in force at once: no part of the form, nothing to save. */
export function AlertKindsCard({ active, channels, github }: { active: boolean; channels: Healthz['alerts']; github: Healthz['github'] }) {
  const alerts = useAlertSwitches(active)
  const silent = channels && !channels.browser && !channels.push && !channels.ntfy
  return (
    <section aria-label="What you hear about">
      <h3 className="mb-2 px-1.5 text-sm font-semibold">What you hear about</h3>
      <div className="space-y-2">
        <AlertSwitches {...alerts} github={github} />
        {silent && <p className="px-1.5 text-xs text-muted-foreground">No channel is on, so nothing is sent.</p>}
      </div>
    </section>
  )
}
