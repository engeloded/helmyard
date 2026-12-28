import { useId } from 'react'
import type { RemoteWay } from '@/api/remote'

const WAYS: Record<RemoteWay, { name: string; about: string; suggested?: boolean }> = {
  tailscale: { name: 'Tailscale', about: 'Private. Needs the Tailscale app on your phone too.', suggested: true },
  cloudflare: { name: 'Cloudflare', about: 'No app on the phone. Needs a domain at Cloudflare, which can read the traffic.' },
  other: { name: 'Other', about: 'I have my own https address.' },
}

interface Props {
  ways: RemoteWay[]
  /** "" before a choice, so that no program is asked before the user wants it. */
  way: RemoteWay | ''
  busy: boolean
  focus?: boolean
  onChange: (way: RemoteWay) => void
  /** There where no way is an answer too: "Not now" is offered, and chosen while the way is "". */
  onNone?: () => void
}

const card =
  'block cursor-pointer rounded-2xl border border-input bg-background/40 p-3 has-[:checked]:border-ring has-[:checked]:shadow-[0_0_0_1px_hsl(var(--ring))] has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring'
const radio = 'h-4 w-4 shrink-0 accent-primary'


export function WayChoice({ ways, way, busy, focus, onChange, onNone }: Props) {
  const id = useId()
  return (
    <fieldset disabled={busy} className="min-w-0">
      <legend className="mb-2 font-medium">How should your devices connect?</legend>
      <div className={`grid gap-2 ${!onNone && ways.length > 2 ? 'sm:grid-cols-3' : 'sm:grid-cols-2'}`}>
        {ways.map((one) => (
          <label key={one} className={card}>
            <span className="flex items-center gap-2 font-medium">
              <input type="radio" name={id} autoFocus={focus && way === one} className={radio} checked={way === one} onChange={() => onChange(one)} />
              {WAYS[one].name}
              {WAYS[one].suggested && <span className="rounded-full border border-primary/50 px-2 text-xs font-normal">Suggested</span>}
            </span>
            <span className="mt-1 block text-xs text-muted-foreground">{WAYS[one].about}</span>
          </label>
        ))}
        {onNone && (
          <label className={card}>
            <span className="flex items-center gap-2 font-medium">
              <input type="radio" name={id} className={radio} checked={way === ''} onChange={onNone} />
              Not now
            </span>
            <span className="mt-1 block text-xs text-muted-foreground">Settings, Remote access, has this at any time.</span>
          </label>
        )}
      </div>
    </fieldset>
  )
}
