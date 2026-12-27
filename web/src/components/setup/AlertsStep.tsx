import type { ComponentProps } from 'react'
import { PushControl } from '@/components/advanced/NotificationBell'
import type { ConfigField } from '@/api/types'
import { usePushSubscription } from '@/hooks/usePushSubscription'
import type { Draft } from '@/lib/setupText'
import { NtfyStep } from './NtfyStep'
import { SetupField } from './SetupField'

type Props = ComponentProps<typeof NtfyStep> & { fields: ConfigField[] }

/** How the user hears that an agent needs them: in the browser, and through ntfy. */
export function AlertsStep({ fields, ...ntfy }: Props) {
  const { draft, onChange } = ntfy
  const push = usePushSubscription()
  const flag = (path: string, key: 'browser' | 'phone') => (
    <SetupField fields={fields} path={path} value={draft[key]} onSet={(next) => onChange({ ...draft, [key]: next === true })} />
  )
  return (
    <div className="space-y-4">
      {flag('alerts.browser', 'browser')}
      {flag('alerts.phone', 'phone')}
      {draft.phone && push.available && <PushControl push={push} />}
      {draft.phone && !push.available && <p className="text-muted-foreground">{push.reason || 'After the setup, turn it on for a device with the bell.'}</p>}
      <NtfyStep {...ntfy} />
    </div>
  )
}
