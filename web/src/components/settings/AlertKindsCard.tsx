import type { Healthz } from '@/api/types'
import { AlertSwitches } from '@/components/advanced/AlertSwitches'
import { useAlertSwitches } from '@/hooks/useAlertSwitches'

/** The kinds of alert in the Settings. They are in force at once: no part of the form, nothing to save. */
export function AlertKindsCard({ active, channels }: { active: boolean; channels: Healthz['alerts'] }) {
  const alerts = useAlertSwitches(active)
  const silent = channels && !channels.browser && !channels.push && !channels.ntfy
  return (
    <section aria-label="What you hear about">
      <h3 className="mb-2 px-1.5 text-sm font-semibold">What you hear about</h3>
      <div className="glass space-y-2 rounded-[1.375rem] px-4 py-3">
        <AlertSwitches {...alerts} />
        {silent && <p className="text-xs text-muted-foreground">No channel is on, so nothing is sent.</p>}
      </div>
    </section>
  )
}
