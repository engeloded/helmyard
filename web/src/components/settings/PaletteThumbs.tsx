// A small picture of each theme below the choice of it. The choice itself is the box above, which keys
// and screen readers use; a picture only sets it by a click.
import { cn } from '@/lib/utils'

/** What stands in each scene that tells it apart. The colours are those of regions.css. */
const SIGNS: Record<string, React.ReactNode> = {
  bay: <path d="M66 30L68 14H72L74 30ZM68 11H72V14H68Z" />,
  fern: <><circle cx="64" cy="17" r="7" /><circle cx="73" cy="20" r="6" /><circle cx="69" cy="12" r="6" /><path d="M68 20H70V30H68Z" /></>,
  lagoon: <><circle cx="44" cy="19" r="8" /><path d="M72 30Q70 18 66 12Q72 10 74 12Q78 8 80 14Q75 12 73 15Q74 22 75 30Z" /></>,
  lichen: <><circle cx="62" cy="21" r="6" /><circle cx="70" cy="17" r="8" /><path d="M69 22H71V30H69Z" /></>,
  iris: <><path d="M68 9L74 20H71L76 30H60L65 20H62Z" /><circle cx="20" cy="8" r="1.5" /><circle cx="38" cy="15" r="1.2" /><circle cx="52" cy="6" r="1.6" /><circle cx="12" cy="20" r="1" /></>,
}

/** The four seasons side by side. */
function Seasons() {
  return (
    <svg viewBox="0 0 88 48" className="block h-full w-full">
      {['iris', 'fern', 'lagoon', 'lichen'].map((name, i) => (
        <g key={name} data-thumb={name}>
          <rect x={i * 22} width="22" height="30" fill="var(--thumb-sky)" />
          <rect x={i * 22} y="30" width="22" height="18" fill="var(--thumb-water)" />
          <path d={`M${i * 22} 30v-8q11 -6 22 2v6Z`} fill="var(--thumb-land)" />
          <circle cx={i * 22 + 11} cy="14" r="4" fill="var(--thumb-sign)" />
        </g>
      ))}
    </svg>
  )
}

function Thumb({ name }: { name: string }) {
  const sign = SIGNS[name]
  return (
    <svg viewBox="0 0 88 48" className="block h-full w-full">
      <rect width="88" height="30" fill="var(--thumb-sky)" />
      <rect y="30" width="88" height="18" fill="var(--thumb-water)" />
      {sign ? (
        <>
          <path d="M0 30V20Q18 16 40 30ZM52 30Q70 22 88 20V30Z" fill="var(--thumb-land)" />
          <g fill="var(--thumb-sign)">{sign}</g>
        </>
      ) : (
        <g fill="var(--thumb-land)">
          <rect x="10" y="10" width="34" height="5" rx="2.5" fill="var(--thumb-sign)" />
          <rect x="10" y="21" width="62" height="4" rx="2" />
          <rect x="10" y="35" width="48" height="4" rx="2" />
        </g>
      )}
    </svg>
  )
}

export function PaletteThumbs({ choices, chosen, onPick }: { choices: string[]; chosen: string; onPick: (choice: string) => void }) {
  return (
    <div aria-hidden="true" data-palette-thumbs className="mt-2 grid grid-cols-[repeat(auto-fill,minmax(4.5rem,1fr))] gap-2">
      {choices.map((choice) => (
        <div
          key={choice}
          data-thumb={choice}
          onClick={() => onPick(choice)}
          className={cn('aspect-[88/48] cursor-pointer overflow-hidden rounded-lg border-2', choice === chosen ? 'border-primary' : 'border-border')}
        >
          {choice === 'seasons' ? <Seasons /> : <Thumb name={choice} />}
        </div>
      ))}
    </div>
  )
}
