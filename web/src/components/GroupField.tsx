import { useId } from 'react'
import { NEW_GROUP, type GroupChoice } from '@/lib/groups'

interface GroupFieldProps {
  className: string
  groups: { key: string; title: string }[]
  value: GroupChoice
  onChange: (value: GroupChoice) => void
  /** Only a session that is there can be taken out of its group. */
  hasNone?: boolean
  disabled?: boolean
}

/** Chooses the group of a session: by itself, one that is there, or a new one. */
export function GroupField({ className, groups, value, onChange, hasNone, disabled }: GroupFieldProps) {
  const id = useId()
  return (
    <div className="space-y-1">
      <label htmlFor={id} className="text-xs text-muted-foreground">Group</label>
      <select id={id} className={className} disabled={disabled} value={value.key} onChange={(e) => onChange({ ...value, key: e.target.value })}>
        <option value="">Automatic</option>
        {hasNone && <option value="none">No group</option>}
        {groups.map(({ key, title }) => (
          <option key={key} value={key}>{title}</option>
        ))}
        <option value={NEW_GROUP}>New group…</option>
      </select>
      {value.key === NEW_GROUP && (
        <input
          className={className}
          disabled={disabled}
          aria-label="Name of the new group"
          placeholder="Name of the new group"
          maxLength={200}
          autoFocus
          value={value.name}
          onChange={(e) => onChange({ ...value, name: e.target.value })}
        />
      )}
    </div>
  )
}
