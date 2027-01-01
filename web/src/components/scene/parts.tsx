// The parts that stand in more than one of the scenes: the lighthouse, and the boats.
import { round } from './geometry'

export const ink = (name: string) => `hsl(var(--cove-${name}))`

/** What winter lays on a thing. */
export const SNOW = 'var(--art-snow)'

export type Mooring = { at: [number, number]; size: number; flip?: boolean }

/** A moored sailing boat with its sail furled and a light in the cabin, and one at the masthead while its
 *  session runs. Its waterline is at y = 0. */
export function Boat({ at: [x, y], size, flip, lit = false, snow = false }: Mooring & { lit?: boolean; snow?: boolean }) {
  return (
    <g data-boat transform={`translate(${x} ${y}) scale(${flip ? -size : size} ${size})`}>
      <g opacity="0.34">
        <path d="M-22 1H23L16 7H-14Z" fill={ink('hull')} />
        <path d="M-1 7L1 20L-2 31L1 44" fill="none" stroke={ink('mast')} strokeWidth="1.2" />
        <path d="M-13 10H-4M-11 15H-6" stroke={ink('lamp')} strokeWidth="1.3" strokeLinecap="round" />
      </g>
      <path d="M0 -6V-54" stroke={ink('mast')} strokeWidth="1.5" />
      <path d="M0 -53L24 -5M0 -53L-22 -5" stroke={ink('mast')} strokeWidth="0.55" opacity="0.7" />
      <path d="M0 -15H-19Q-20 -19 -15 -18.6L0 -19.5Z" fill={ink('sail')} />
      <path d="M-13 -5L-10 -10H5L9 -5Z" fill={ink('sail')} />
      <rect x="-8" y="-8.6" width="3.4" height="2.2" rx="0.6" fill={ink('lamp')} />
      <rect x="-2" y="-8.6" width="3.4" height="2.2" rx="0.6" fill={ink('lamp')} />
      {lit && (
        <g data-boat-light fill="hsl(var(--primary))">
          <circle cy="-56" r="7" opacity="0.25" />
          <circle cy="-56" r="3" />
        </g>
      )}
      <path d="M-23 -6H26Q21 1 15 1H-16Q-21 0 -23 -6Z" fill={ink('hull')} />
      <path d="M-22.5 -4.6H24.8" stroke={ink('sail')} strokeWidth="1" opacity="0.8" />
      {snow && (
        <>
          <path d="M-23 -6Q-18 -10 -12 -8Q-4 -12 4 -9Q12 -11 18 -8L26 -6Z" fill={SNOW} />
          <path d="M-19 -18Q-12 -22 0 -20" fill="none" stroke={SNOW} strokeWidth="3" strokeLinecap="round" />
        </>
      )}
    </g>
  )
}

/** The lighthouse, which stands with its foot at (600, 232). */
export function Lighthouse({ snow = false }: { snow?: boolean }) {
  return (
    <>
      <path d="M588.5 232L593 156H607L611.5 232Z" fill={ink('tower')} />
      <path d="M600 156H607L611.5 232H602Z" fill={ink('tower-shade')} />
      <path d="M591.7 178H608.3L609.5 198H590.5Z" fill={ink('band')} />
      <path d="M590 152.5H610V156H590Z" fill={ink('band')} />
      <path d="M594.5 138.5H605.5V152.5H594.5Z" fill={ink('glass')} />
      <path d="M592.5 139Q600 126 607.5 139Z" fill={ink('band')} />
      <path d="M600 124V132" stroke={ink('band')} strokeWidth="1.4" />
      {snow && (
        <>
          <path d="M592 140Q600 123 608 140Q604 134 600 136Q596 133 592 140Z" fill={SNOW} />
          <path d="M589 152H611" stroke={SNOW} strokeWidth="3" strokeLinecap="round" />
        </>
      )}
    </>
  )
}

/** The lamp while something needs the user: its halo and its pane, in amber. */
export function Lamp({ halo, radius }: { halo: string; radius: number }) {
  return (
    <>
      <defs>
        <radialGradient id={halo}>
          <stop offset="0" stopColor="hsl(var(--signal))" stopOpacity="0.75" />
          <stop offset="0.3" stopColor="hsl(var(--signal))" stopOpacity="0.26" />
          <stop offset="1" stopColor="hsl(var(--signal))" stopOpacity="0" />
        </radialGradient>
      </defs>
      <circle cx="600" cy="144.5" r={round(radius)} fill={`url(#${halo})`} />
      <rect x="595.5" y="139.5" width="9" height="10.5" rx="1.5" fill="hsl(var(--signal))" />
    </>
  )
}
