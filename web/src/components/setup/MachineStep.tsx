import type { SetupInfo } from '@/api/setup'
import type { ConfigField } from '@/api/types'
import type { Draft } from '@/lib/setupText'
import { ListenStep } from './ListenStep'
import { SetupField } from './SetupField'

interface Props {
  info: SetupInfo
  fields: ConfigField[]
  draft: Draft
  onChange: (next: Draft) => void
}

/** Where SessionBay is served, its shell, and how it looks and updates. */
export function MachineStep({ info, fields, draft, onChange }: Props) {
  return (
    <div className="space-y-5">
      <ListenStep info={info} listen={draft.listen} onChange={(listen) => onChange({ ...draft, listen })} />
      <SetupField fields={fields} path="shell" value={draft.shell} onSet={(next) => onChange({ ...draft, shell: Array.isArray(next) ? next.map(String) : [] })} />
      <SetupField fields={fields} path="updates.check" value={draft.updateCheck} onSet={(next) => onChange({ ...draft, updateCheck: next === true })} />
      <SetupField fields={fields} path="theme.palette" value={draft.palette} onSet={(next) => onChange({ ...draft, palette: String(next) })} />
    </div>
  )
}
