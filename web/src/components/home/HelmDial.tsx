/** The hours stand where a ship's wheel has its handles, at every twelfth of the turn. */
const HOURS = Array.from({ length: 12 }, (_, i) => i * 30)

/** One turned handle, as it stands at the top of the wheel. */
const HANDLE = 'M-1.5-37.5L-1.1-39.4C-2.5-40.8-2.5-43-1.7-45.2Q-1.3-47 0-47T1.7-45.2C2.5-43 2.5-40.8 1.1-39.4L1.5-37.5Z'
/** The handle that is up when the rudder is straight. It is larger, so that twelve is found by it. */
const KING_HANDLE = 'M-2.3-37.5L-1.8-39.4C-3.9-41-3.8-44-2.6-47.2Q-2-49.6 0-49.6T2.6-47.2C3.8-44 3.9-41 1.8-39.4L2.3-37.5Z'

/** A ship's wheel that tells the time. The time stands beside it in words, so it says nothing itself. */
export function HelmDial({ hours, minutes, className }: { hours: number; minutes: number; className?: string }) {
  return (
    <svg data-helm viewBox="-50 -50 100 100" aria-hidden="true" className={className}>
      <circle r="31" className="fill-[hsl(var(--glass)/var(--glass-lit))]" />
      <circle r="33.5" fill="none" strokeWidth="7" className="stroke-primary/20 dark:stroke-foreground/20" />
      <g className="fill-primary dark:fill-foreground">
        {HOURS.map((angle) => (
          <path key={angle} d={angle === 0 ? KING_HANDLE : HANDLE} transform={`rotate(${angle})`} />
        ))}
      </g>
      <g className="stroke-primary dark:stroke-foreground" strokeWidth="1.3">
        {HOURS.map((angle) => (
          <g key={angle} transform={`rotate(${angle})`}>
            <path d="M0-30V-37" />
            <path d="M0-7V-30" opacity="0.28" />
          </g>
        ))}
      </g>
      <g fill="none" className="stroke-primary dark:stroke-foreground">
        <circle r="37" strokeWidth="1.8" />
        <circle r="30" strokeWidth="1.2" />
      </g>
      <g className="stroke-foreground dark:stroke-primary" strokeLinecap="round">
        <path data-hand="hour" d="M0 0V-16" strokeWidth="3.6" transform={`rotate(${(hours % 12) * 30 + minutes / 2})`} />
        <path data-hand="minute" d="M0 0V-26.5" strokeWidth="2" transform={`rotate(${minutes * 6})`} />
      </g>
      <circle r="4.2" className="fill-foreground dark:fill-primary" />
      <circle r="1.5" className="fill-background" />
    </svg>
  )
}
