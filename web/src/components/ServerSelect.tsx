import { useShell } from '@/routes/shellContext'

interface ServerSelectProps {
  id?: string
  className: string
  /** The key of the chosen server, '' for this one. */
  value: string
  disabled?: boolean
  onChoose: (server: string) => void
}

/** ServerSelect says on which server something starts. Those that take nothing now cannot be chosen. */
export function ServerSelect({ id, className, value, disabled, onChoose }: ServerSelectProps) {
  const { servers = [], selfName } = useShell()
  return (
    <select id={id} aria-label="Server" className={className} value={value} disabled={disabled} onChange={(e) => onChoose(e.target.value)}>
      <option value="">{selfName || 'This server'}</option>
      {servers.map(({ key, name, state, update }) => (
        <option key={key} value={key} disabled={state !== 'online' || Boolean(update)}>
          {name}
          {state !== 'online' ? ' (offline)' : update ? ' (needs an update)' : ''}
        </option>
      ))}
    </select>
  )
}
