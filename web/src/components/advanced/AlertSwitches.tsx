import { useId } from 'react'
import { Switch } from '@/components/ui/switch'
import type { AlertSwitchesState } from '@/hooks/useAlertSwitches'
import { ALERT_KINDS } from '@/lib/alertKinds'

/** The switch of each kind of alert, in the bell and in the Settings. */
export function AlertSwitches({ switches, set, error }: AlertSwitchesState) {
  const id = useId()
  return (
    <div className="space-y-2">
      {error && (
        <p role="alert" className="break-words text-xs text-destructive-text">
          {error}
        </p>
      )}
      {switches && (
        <>
          <ul className="divide-y divide-border">
            {switches.map(({ kind, on }) => (
              <li key={kind} className="flex min-h-11 items-center justify-between gap-3 py-2">
                <div className="min-w-0">
                  <p className="text-sm font-medium">{ALERT_KINDS[kind]!.label}</p>
                  <p id={`${id}-${kind}`} className="text-xs text-muted-foreground">
                    {ALERT_KINDS[kind]!.about}
                  </p>
                </div>
                <Switch checked={on} onChange={(next) => set(kind, next)} aria-label={ALERT_KINDS[kind]!.label} aria-describedby={`${id}-${kind}`} />
              </li>
            ))}
          </ul>
          <p className="text-xs text-muted-foreground">Counts at once, on every channel. Home still shows what waits.</p>
        </>
      )}
    </div>
  )
}
