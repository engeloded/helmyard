import type { ComponentProps } from 'react'
import { PushPanel } from '@/components/PushPanel'
import type { ConfigField } from '@/api/types'
import { NtfyStep } from './NtfyStep'
import { SetupField } from './SetupField'

type Props = ComponentProps<typeof NtfyStep> & { fields: ConfigField[] }

/** How the user hears that an agent needs them: in the browser, and through ntfy. */
export function AlertsStep({ fields, ...ntfy }: Props) {
  const { draft, onChange } = ntfy
  const flag = (path: string, key: 'browser' | 'phone') => (
    <SetupField fields={fields} path={path} value={draft[key]} onSet={(next) => onChange({ ...draft, [key]: next === true })} />
  )
  return (
    <div className="space-y-4">
      {flag('alerts.browser', 'browser')}
      {flag('alerts.phone', 'phone')}
      {draft.phone && <PushPanel className="rounded-2xl border border-border px-4 py-3" />}
      <NtfyStep {...ntfy} />
    </div>
  )
}
