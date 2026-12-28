import { useId } from 'react'
import type { TailscaleEntry, TailscalePort } from '@/api/remote'

const SAYS: Record<TailscaleEntry, string> = {
  none: 'Free.',
  ours: 'Already leads here.',
  foreign: 'Taken: Tailscale serves something else here, which stays as it is.',
  public: 'Taken: Funnel opens it to the whole internet.',
}

export const isFree = ({ entry }: TailscalePort) => entry === 'none' || entry === 'ours'

export function PortChoice({ ports, chosen, busy, onChange }: { ports: TailscalePort[]; chosen?: number; busy: boolean; onChange: (port: number) => void }) {
  const id = useId()
  return (
    <fieldset disabled={busy} className="min-w-0 space-y-2">
      <legend className="mb-2 font-medium">The port of the address</legend>
      {ports.map((one) => (
        <label key={one.port} className="min-tap-44 flex cursor-pointer items-start gap-2 has-[:disabled]:cursor-not-allowed">
          <input type="radio" name={id} className="mt-0.5 h-4 w-4 shrink-0 accent-primary" disabled={!isFree(one)} checked={one.port === chosen} onChange={() => onChange(one.port)} />
          <span className="min-w-0">
            <span className="block">Port {one.port}</span>
            <span className="block break-all font-mono text-xs">{one.origin}</span>
            <span className="block text-xs text-muted-foreground">{SAYS[one.entry]}</span>
          </span>
        </label>
      ))}
    </fieldset>
  )
}
