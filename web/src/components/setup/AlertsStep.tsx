import type { ComponentProps } from 'react'
import { PushPanel } from '@/components/PushPanel'
import { useShell } from '@/routes/shellContext'
import type { ConfigField } from '@/api/types'
import { NtfyStep } from './NtfyStep'
import { SetupField } from './SetupField'

type Props = ComponentProps<typeof NtfyStep> & { fields: ConfigField[] }

/** The Settings say where an address is added, which is no part of the setup. */
const PUSH_ABOUT = 'To each device that turns it on, also while the page is closed. Other devices than this machine have to open SessionBay over https.'

/** How the user hears that an agent needs them: in the browser, and through ntfy. */
export function AlertsStep({ fields, ...ntfy }: Props) {
  const { draft, onChange } = ntfy
  // Only a setup that is run again finds push at work: a first one turns it on at its end.
  const isPushOn = useShell().healthz?.alerts?.push === true
  const flag = (path: string, key: 'browser' | 'phone' | 'hideDetails', about?: string) => (
    <SetupField fields={fields} path={path} about={about} value={draft[key]} onSet={(next) => onChange({ ...draft, [key]: next === true })} />
  )
  return (
    <div className="space-y-4">
      {flag('alerts.browser', 'browser')}
      {flag('alerts.phone', 'phone', PUSH_ABOUT)}
      {draft.phone && flag('alerts.hide_titles', 'hideDetails')}
      {draft.phone &&
        (isPushOn ? (
          <PushPanel className="rounded-2xl border border-border px-4 py-3" />
        ) : (
          <p role="status" className="rounded-2xl border border-border px-4 py-3 text-muted-foreground">
            Web push starts once you finish the setup. Then open the bell at the top of the page and press Enable, on each device that should get alerts.
          </p>
        ))}
      <NtfyStep {...ntfy} />
    </div>
  )
}
