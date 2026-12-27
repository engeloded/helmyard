import type { Home, HostLoad } from '@/api/types'
import { formatBytes } from '@/lib/bytes'
import { dayName } from '@/lib/days'
import { plural } from '@/lib/plural'
import { cn } from '@/lib/utils'

/** The sessions started on each of the last days. */
function Days({ days }: { days: Home['days'] }) {
  const most = Math.max(1, ...days.map((d) => d.started))
  const total = days.reduce((sum, d) => sum + d.started, 0)
  const today = days.at(-1)?.started ?? 0
  // Noon, so that no time zone makes another day of it.
  const say = (d: Home['days'][number]) => `${dayName(`${d.day}T12:00:00`)}: ${plural(d.started, 'session')} started`
  return (
    <div>
      <div className="flex items-end justify-between gap-4">
        <p>
          <span className="block text-[2rem] font-semibold leading-none tracking-[-0.035em] tabular-nums">{today}</span>
          <span className="text-xs text-muted-foreground">started today</span>
        </p>
        <ol aria-label={`${total} sessions started in ${days.length} days`} className="flex h-12 flex-1 items-end justify-end gap-[3px]">
          {days.map((d, i) => (
            <li key={d.day} title={say(d)} className="flex h-full w-full max-w-3 items-end">
              <span className="sr-only">{say(d)}</span>
              <span
                aria-hidden="true"
                className={cn('w-full rounded-t-[3px]', d.started === 0 ? 'bg-border' : i === days.length - 1 ? 'bg-primary' : 'bg-primary/45')}
                style={{ height: d.started === 0 ? 2 : `${Math.max(10, (d.started / most) * 100)}%` }}
              />
            </li>
          ))}
        </ol>
      </div>
      <p className="mt-1 text-right text-xs text-muted-foreground">
        {total} in {days.length} days
      </p>
    </div>
  )
}

/** From here on a meter says that there is little left. */
const NEARLY_FULL = 0.9

function Meter({ label, part, value, title }: { label: string; part: number; value: string; title: string }) {
  const full = part >= NEARLY_FULL
  return (
    <div title={title}>
      <div className="flex justify-between gap-2 text-xs">
        <span className="text-muted-foreground">{label}</span>
        <span className={cn('tabular-nums', full && 'font-medium text-destructive-text')}>{value}</span>
      </div>
      <div
        role="meter"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(Math.min(1, part) * 100)}
        aria-valuetext={title}
        className="mt-1 h-1.5 overflow-hidden rounded-full bg-foreground/10"
      >
        <div className={cn('h-full rounded-full', full ? 'bg-destructive' : 'bg-primary')} style={{ width: `${Math.min(1, part) * 100}%` }} />
      </div>
    </div>
  )
}

function Host({ host }: { host: HostLoad }) {
  const [one, five, fifteen] = host.load
  const of = (used: number, total: number) => `${formatBytes(used)} of ${formatBytes(total)}`
  const percent = (part: number) => `${Math.round(part * 100)}%`
  return (
    <div className="space-y-2.5">
      <Meter
        label="Processors"
        part={one / host.cpus}
        value={percent(one / host.cpus)}
        title={`Load ${one.toFixed(2)}, ${five.toFixed(2)}, ${fifteen.toFixed(2)} on ${plural(host.cpus, 'processor')}`}
      />
      {host.memory_total > 0 && (
        <Meter label="Memory" part={host.memory_used / host.memory_total} value={percent(host.memory_used / host.memory_total)} title={of(host.memory_used, host.memory_total)} />
      )}
      {host.disk_total > 0 && (
        <Meter label="Disk" part={host.disk_used / host.disk_total} value={`${formatBytes(host.disk_total - host.disk_used)} free`} title={of(host.disk_used, host.disk_total)} />
      )}
    </div>
  )
}

/** YardGlance is the state of the yard in a few numbers: what was started, and how busy the machine is. */
export function YardGlance({ home }: { home: Home }) {
  return (
    <div className="glass space-y-4 rounded-[1.375rem] px-4 py-4">
      <Days days={home.days} />
      {home.host && <Host host={home.host} />}
    </div>
  )
}
