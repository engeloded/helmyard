import { useId } from 'react'
import { Switch } from '@/components/ui/switch'
import type { AlertSwitchesState } from '@/hooks/useAlertSwitches'
import { ALERT_KINDS } from '@/lib/alertKinds'
import { cn } from '@/lib/utils'

/** The switch of each kind of alert, in the bell and in the Settings. `rowClassName` sets how far
 *  the rows stand apart, to match what is around them. */
export function AlertSwitches({ switches, set, error, rowClassName = 'py-4' }: AlertSwitchesState & { rowClassName?: string }) {
  const id = useId()
  return (
    <div className="space-y-2">
      {error && (
        <p role="alert" className="break-words px-1.5 text-xs text-destructive-text">
          {error}
        </p>
      )}
      {switches && (
        <>
          {/* The same card as around the other settings. */}
          <ul className="glass divide-y divide-border rounded-[1.375rem] px-4">
            {switches.map(({ kind, on }) => (
              <li key={kind} className={cn('flex min-h-11 items-center justify-between gap-6', rowClassName)}>
                <div className="min-w-0 space-y-0.5">
                  <p className="text-sm font-medium">{ALERT_KINDS[kind]!.label}</p>
                  <p id={`${id}-${kind}`} className="text-xs text-muted-foreground">
                    {ALERT_KINDS[kind]!.about}
                  </p>
                </div>
                <Switch checked={on} onChange={(next) => set(kind, next)} aria-label={ALERT_KINDS[kind]!.label} aria-describedby={`${id}-${kind}`} />
              </li>
            ))}
          </ul>
          <p className="px-1.5 text-xs text-muted-foreground">Counts at once, on every channel. Home still shows what waits.</p>
        </>
      )}
    </div>
  )
}
