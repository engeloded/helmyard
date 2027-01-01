// The sheltered cove behind the app: headlands on both sides of still water, a lighthouse, whose lamp is
// lit while something needs the user, and a moored boat for each open session. Each side is drawn from its
// own edge, so that a wide window only gets more water. The colours are the --cove tokens of index.css and
// cove.css places the parts. Each palette with a scene is a season, whose art is in scene/seasons; paper and
// graphite have no scene.
import { memo, useId, type ReactNode } from 'react'
import { HORIZON, pines } from './scene/geometry'
import { Boat, ink, Lamp, Lighthouse, SNOW, type Mooring } from './scene/parts'
import { isPlain, usePalette, useSeason, type SeasonArt } from './scene/season'

/** What stands at the shore, and again upside down in the water, where it fades. */
function Mirrored({ width, children }: { width: number; children: ReactNode }) {
  const id = useSvgId()
  return (
    <>
      <defs>
        <g id={id}>{children}</g>
        <linearGradient id={`${id}-fade`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="white" stopOpacity="0.62" />
          <stop offset="1" stopColor="white" stopOpacity="0" />
        </linearGradient>
        <mask id={`${id}-mask`} maskUnits="userSpaceOnUse" x="0" y={HORIZON} width={width} height="150">
          <rect x="0" y={HORIZON} width={width} height="150" fill={`url(#${id}-fade)`} />
        </mask>
      </defs>
      <g mask={`url(#${id}-mask)`}>
        <use href={`#${id}`} transform={`matrix(1 0 0 -1 0 ${2 * HORIZON})`} />
      </g>
      <use href={`#${id}`} />
    </>
  )
}

/** An id of its own for what a drawing refers to. */
const useSvgId = () => `cove${useId().replace(/[^\w-]/g, '')}`

/** Where boats lie, beside the lighthouse at x = 600, in the order in which they are taken. */
const MOORINGS: Mooring[] = [
  { at: [356, 297], size: 0.95 },
  { at: [470, 278], size: 0.58, flip: true },
  { at: [654, 289], size: 0.6 },
  { at: [250, 272], size: 0.46, flip: true },
  { at: [535, 315], size: 0.5 },
  { at: [196, 309], size: 0.62 },
  { at: [420, 267], size: 0.34, flip: true },
  { at: [294, 320], size: 0.46, flip: true },
]

const LEFT_PINES = pines([[262, 190, 34], [283, 197, 44], [306, 204, 31], [330, 212, 38], [352, 220, 26], [384, 230, 22]])
const RIGHT_PINES = pines([[712, 196, 36], [735, 188, 46], [757, 181, 33], [792, 169, 42], [818, 160, 52], [846, 150, 38]])

function LeftShore({ season }: { season?: SeasonArt }) {
  const art = season?.left
  return (
    <svg viewBox="0 0 760 520" className="cove-left">
      {art?.sky}
      <Mirrored width={760}>
        <path d="M0 176C90 168 170 188 262 204C380 224 470 222 560 240C640 253 700 258 760 260H0Z" fill={ink('far')} />
        <path d="M0 108C70 112 120 146 186 164C250 180 300 192 350 214C400 234 440 246 486 260H0Z" fill={ink('near')} />
        {!season?.ownPines && <path d={LEFT_PINES} fill={ink('near')} />}
        {art?.land}
      </Mirrored>
      {art?.water}
      {art?.air}
    </svg>
  )
}

/** The lamp on the water: how far down, half the length, how far aside, and how bright. */
const GLEAMS = [[292, 9, 0, 0.9], [301, 14, 2, 0.75], [312, 10, -3, 0.6], [324, 17, 1, 0.45], [338, 12, 4, 0.32], [354, 19, -2, 0.2]]

/** The light points up the bay. Everything of it is there all the time, and only shows once the lamp is lit. */
function LitLamp() {
  const id = useSvgId()
  return (
    <g className="cove-lit">
      <defs>
        <linearGradient id={`${id}-beam`} gradientUnits="userSpaceOnUse" x1="600" y1="0" x2="60" y2="0">
          <stop offset="0" stopColor="hsl(var(--signal))" stopOpacity="0.5" />
          <stop offset="0.2" stopColor="hsl(var(--signal))" stopOpacity="0.17" />
          <stop offset="0.6" stopColor="hsl(var(--signal))" stopOpacity="0.05" />
          <stop offset="1" stopColor="hsl(var(--signal))" stopOpacity="0" />
        </linearGradient>
        <linearGradient id={`${id}-beam-back`} gradientUnits="userSpaceOnUse" x1="600" y1="0" x2="860" y2="0">
          <stop offset="0" stopColor="hsl(var(--signal))" stopOpacity="0.34" />
          <stop offset="1" stopColor="hsl(var(--signal))" stopOpacity="0" />
        </linearGradient>
        <linearGradient id={`${id}-gleam`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="hsl(var(--signal))" stopOpacity="0.5" />
          <stop offset="1" stopColor="hsl(var(--signal))" stopOpacity="0" />
        </linearGradient>
      </defs>
      <path d="M600 142L60 62V156L600 147Z" fill={`url(#${id}-beam)`} />
      <path d="M600 143L60 82V142L600 146Z" fill={`url(#${id}-beam)`} />
      <path d="M600 142L860 120V152L600 147Z" fill={`url(#${id}-beam-back)`} />
      <Lamp halo={`${id}-halo`} radius={74} />
      <path d="M593 290H607L615 392H585Z" fill={`url(#${id}-gleam)`} />
      <g fill="hsl(var(--signal))">
        {GLEAMS.map(([y, half, drift, opacity]) => <ellipse key={y} cx={600 + drift} cy={y} rx={half} ry="1.4" opacity={opacity} />)}
      </g>
    </g>
  )
}

type Fleet = { boats: number; running: number }

function RightShore({ boats, running, season }: Fleet & { season?: SeasonArt }) {
  const art = season?.right
  const snow = season?.snow
  return (
    <svg viewBox="0 0 900 520" className="cove-right">
      {art?.sky}
      <Mirrored width={900}>
        <path d="M0 260C110 256 190 240 290 232C400 222 470 206 580 200C690 192 790 170 900 150V260Z" fill={ink('far')} />
        <path d="M330 260C420 250 470 236 560 232C660 226 740 196 900 176V260Z" fill={ink('mid')} />
        <path d="M506 260C530 246 556 234 590 231C640 228 668 220 704 203C770 178 820 164 900 132V260Z" fill={ink('near')} />
        {!season?.ownPines && <path d={RIGHT_PINES} fill={ink('near')} />}
        {art?.land}
        <path d="M630 228V214L643 205L656 214V226Z" fill={ink('house')} />
        <path d="M627 215L643 203L659 215L657 217L643 207L629 217Z" fill={ink('near')} />
        {snow && <path d="M624 217L643 200L662 217L655 215L650 218L643 208L636 217L630 214Z" fill={SNOW} />}
        <Lighthouse snow={snow} />
      </Mirrored>
      <rect x="640" y="215" width="5.500" height="6" rx="0.800" fill={ink('lamp')} />
      {art?.water}
      <LitLamp />
      {/* The farthest first, so that a nearer boat lies in front. */}
      {MOORINGS.slice(0, boats).map((mooring, i) => ({ ...mooring, lit: i < running })).sort((a, b) => a.at[1] - b.at[1]).map((boat) => (
        <Boat key={boat.at[0]} {...boat} snow={snow} />
      ))}
      {art?.air}
    </svg>
  )
}

/** Slivers of sky on the water: where each lies, and half its length. They end before the page's text begins. */
const GLINTS = [
  [60, 5, 34], [214, 4, 22], [352, 7, 40], [508, 5, 26], [655, 6, 36], [800, 4, 24], [130, 13, 20], [286, 16, 30], [446, 14, 18],
  [590, 17, 28], [742, 15, 20], [48, 26, 26], [220, 29, 18], [392, 27, 34], [548, 31, 16], [700, 28, 28], [150, 41, 30], [480, 44, 24], [770, 42, 18],
]

const STARS = [
  [36, 34, 1], [118, 92, 0.7], [190, 22, 0.8], [262, 66, 1.1], [344, 30, 0.7], [402, 108, 0.8], [470, 48, 0.9], [548, 16, 0.7], [596, 82, 1], [668, 40, 0.7], [700, 118, 0.6], [80, 138, 0.6],
]

/** Drawn again only when the palette, the number of boats or of their lights changes. */
export const Cove = memo(function Cove({ boats, running }: Fleet) {
  const palette = usePalette()
  const season = useSeason(palette)
  const id = useSvgId()
  if (isPlain(palette)) return null
  return (
    <div aria-hidden="true" data-cove data-season={season ? palette : undefined} className="cove">
      {/* The drawings, apart from the sky behind them, so that they can leave room for what is read. */}
      <div className="cove-art">
        <svg className="cove-stars">
          <pattern id={`${id}-sky`} width="720" height="170" patternUnits="userSpaceOnUse">
            {STARS.map(([x, y, r]) => <circle key={x} cx={x} cy={y} r={r} fill={ink('star')} />)}
          </pattern>
          <rect width="100%" height="100%" fill={`url(#${id}-sky)`} />
        </svg>
        <LeftShore season={season} />
        <RightShore boats={boats} running={running} season={season} />
        <svg className="cove-glints">
          <pattern id={`${id}-water`} width="860" height="60" patternUnits="userSpaceOnUse">
            {GLINTS.map(([x, y, half]) => (
              <ellipse key={`${x} ${y}`} cx={x} cy={y} rx={half} ry={0.5 + y / 60} fill={ink('glint')} opacity={0.5 - y / 120} />
            ))}
          </pattern>
          <rect width="100%" height="60" fill={`url(#${id}-water)`} />
        </svg>
        {season?.over}
      </div>
    </div>
  )
})
