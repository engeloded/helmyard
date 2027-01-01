// The sheltered cove behind the app: headlands on both sides of still water, a lighthouse, whose lamp is
// lit while something needs the user, and a moored boat for each open session. Each side is drawn from its
// own edge, so that a wide window only gets more water. The colours are the --cove tokens of index.css,
// and cove.css places the parts and shows each palette its own small detail.
import { memo } from 'react'

/** Where the water begins, in the drawings. cove.css puts this line on --cove-horizon. */
const HORIZON = 260

const ink = (name: string) => `hsl(var(--cove-${name}))`

/** What stands at the shore, and again upside down in the water, where it fades. */
function Mirrored({ id, width, children }: { id: string; width: number; children: React.ReactNode }) {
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

type Mooring = { at: [number, number]; size: number; flip?: boolean }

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

/** A moored sailing boat with its sail furled and a light in the cabin, and one at the masthead while its
 *  session runs. Its waterline is at y = 0. */
function Boat({ at: [x, y], size, flip, lit }: Mooring & { lit: boolean }) {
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
    </g>
  )
}

/** A pine, from its foot. */
const pine = (x: number, y: number, h: number) =>
  `M${x} ${y - h}L${x + h * 0.17} ${y - h * 0.58}H${x + h * 0.09}L${x + h * 0.25} ${y - h * 0.26}H${x + h * 0.12}L${x + h * 0.3} ${y + 2}H${x - h * 0.3}L${x - h * 0.12} ${y - h * 0.26}H${x - h * 0.25}L${x - h * 0.09} ${y - h * 0.58}H${x - h * 0.17}Z`

/** The snow on the top of a pine. */
const tip = (x: number, y: number, h: number) => `M${x} ${y - h}L${x + h * 0.15} ${y - h * 0.63}L${x} ${y - h * 0.7}L${x - h * 0.15} ${y - h * 0.63}Z`

const LEFT_TREES = [[262, 190, 34], [283, 197, 44], [306, 204, 31], [330, 212, 38], [352, 220, 26], [384, 230, 22]]
const RIGHT_TREES = [[712, 196, 36], [735, 188, 46], [757, 181, 33], [792, 169, 42], [818, 160, 52], [846, 150, 38]]
const LEFT_PINES = LEFT_TREES.map(([x, y, h]) => pine(x, y, h)).join('')
const RIGHT_PINES = RIGHT_TREES.map(([x, y, h]) => pine(x, y, h)).join('')

const LEFT_DRIFTS = [
  'M0 108C70 112 120 146 186 164C250 180 300 192 350 214C400 234 440 246 486 260C430 258 398 240 346 238C300 236 270 206 214 206C150 206 118 166 62 162C38 160 16 152 0 150Z',
  'M0 260V252C50 245 96 259 168 254C236 249 270 258 342 254C400 251 444 256 486 260Z',
]
const RIGHT_DRIFTS = [
  'M506 260C530 246 556 234 590 231C640 228 668 220 704 203C770 178 820 164 900 132V168C862 172 838 194 792 196C748 198 734 228 682 230C640 232 622 248 584 248C552 248 532 258 506 260Z',
  'M506 260C560 252 604 258 664 253C724 248 770 257 830 251C858 248 884 252 900 249V260Z',
]

/** Winter's snow: lines along the ridges and the shore by day, and by night soft drifts that lie on the
 *  slopes and fade into them. The trees are tipped with it. */
function Snow({ id, ridges, trees, shore, drifts }: { id: string; ridges: string; trees: number[][]; shore: string; drifts: string[] }) {
  return (
    <g className="cove-detail-iris">
      <g className="cove-by-day" fill="none" stroke={ink('detail')} strokeLinecap="round">
        <path d={ridges} strokeWidth="5" opacity="0.65" />
        <path d={shore} strokeWidth="3" opacity="0.6" />
      </g>
      <g className="cove-by-night" fill={`url(#${id})`}>
        <linearGradient id={id} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor={ink('detail')} stopOpacity="0.62" />
          <stop offset="1" stopColor={ink('detail')} stopOpacity="0.12" />
        </linearGradient>
        {drifts.map((d) => <path key={d} d={d} />)}
      </g>
      <path d={trees.map(([x, y, h]) => tip(x, y, h)).join('')} fill={ink('detail')} />
    </g>
  )
}

/** Spring's meadow edge along the shore by day, and its fireflies over it by night. */
function Spring({ meadow, flies }: { meadow: string; flies: number[][] }) {
  return (
    <g className="cove-detail-fern">
      <path className="cove-by-day" d={meadow} fill={ink('detail')} />
      <g className="cove-by-night" fill={ink('detail')}>
        {flies.map(([x, y]) => (
          <g key={x}>
            <circle cx={x} cy={y} r="7" opacity="0.2" />
            <circle cx={x} cy={y} r="2.3" opacity="0.9" />
          </g>
        ))}
      </g>
    </g>
  )
}

/** Where summer's sun or moon lies on the water: how far down, half the length. */
const SUN_PATH = [[266, 13], [274, 24], [285, 17], [297, 30], [311, 21], [327, 34], [345, 25], [365, 38]]

/** Summer's moon, which is the sun by day, and its path on the water. */
function Summer() {
  return (
    <g className="cove-detail-lagoon" fill={ink('detail')}>
      <circle cx="715" cy="72" r="38" opacity="0.14" />
      <circle cx="715" cy="72" r="19" />
      {SUN_PATH.map(([y, half], i) => <ellipse key={y} cx={715 + (i % 2 ? 5 : -4)} cy={y} rx={half * 0.8} ry="1.6" opacity={0.85 - i * 0.07} />)}
    </g>
  )
}

function LeftShore() {
  return (
    <svg viewBox="0 0 760 520" className="cove-left">
      <Mirrored id="cove-left-land" width={760}>
        <path d="M0 176C90 168 170 188 262 204C380 224 470 222 560 240C640 253 700 258 760 260H0Z" fill={ink('far')} />
        <path d="M0 108C70 112 120 146 186 164C250 180 300 192 350 214C400 234 440 246 486 260H0Z" fill={ink('near')} />
        <path d={LEFT_PINES} fill={ink('near')} />
        <Snow id="cove-left-snow" drifts={LEFT_DRIFTS} ridges="M0 108C70 112 120 146 186 164C250 180 300 192 350 214C400 234 440 246 486 260" trees={LEFT_TREES} shore="M0 258H486" />
        <Spring meadow="M0 250C90 244 160 252 240 250C330 247 400 254 486 260H0Z" flies={[[228, 240], [262, 252], [318, 244], [405, 250], [452, 238]]} />
      </Mirrored>
    </svg>
  )
}

/** The lamp on the water: how far down, half the length, how far aside, and how bright. */
const GLEAMS = [[292, 9, 0, 0.9], [301, 14, 2, 0.75], [312, 10, -3, 0.6], [324, 17, 1, 0.45], [338, 12, 4, 0.32], [354, 19, -2, 0.2]]

/** The light points up the bay. Everything of it is there all the time, and only shows once the lamp is lit. */
function LitLamp() {
  return (
    <g className="cove-lit">
      <defs>
        <linearGradient id="cove-beam" gradientUnits="userSpaceOnUse" x1="600" y1="0" x2="60" y2="0">
          <stop offset="0" stopColor="hsl(var(--signal))" stopOpacity="0.5" />
          <stop offset="0.2" stopColor="hsl(var(--signal))" stopOpacity="0.17" />
          <stop offset="0.6" stopColor="hsl(var(--signal))" stopOpacity="0.05" />
          <stop offset="1" stopColor="hsl(var(--signal))" stopOpacity="0" />
        </linearGradient>
        <linearGradient id="cove-beam-back" gradientUnits="userSpaceOnUse" x1="600" y1="0" x2="860" y2="0">
          <stop offset="0" stopColor="hsl(var(--signal))" stopOpacity="0.34" />
          <stop offset="1" stopColor="hsl(var(--signal))" stopOpacity="0" />
        </linearGradient>
        <linearGradient id="cove-gleam" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="hsl(var(--signal))" stopOpacity="0.5" />
          <stop offset="1" stopColor="hsl(var(--signal))" stopOpacity="0" />
        </linearGradient>
        <radialGradient id="cove-halo">
          <stop offset="0" stopColor="hsl(var(--signal))" stopOpacity="0.75" />
          <stop offset="0.3" stopColor="hsl(var(--signal))" stopOpacity="0.26" />
          <stop offset="1" stopColor="hsl(var(--signal))" stopOpacity="0" />
        </radialGradient>
      </defs>
      <path d="M600 142L60 62V156L600 147Z" fill="url(#cove-beam)" />
      <path d="M600 143L60 82V142L600 146Z" fill="url(#cove-beam)" />
      <path d="M600 142L860 120V152L600 147Z" fill="url(#cove-beam-back)" />
      <circle cx="600" cy="144.500" r="74" fill="url(#cove-halo)" />
      <rect x="595.500" y="139.500" width="9" height="10.500" rx="1.500" fill="hsl(var(--signal))" />
      <path d="M593 290H607L615 392H585Z" fill="url(#cove-gleam)" />
      <g fill="hsl(var(--signal))">
        {GLEAMS.map(([y, half, drift, opacity]) => <ellipse key={y} cx={600 + drift} cy={y} rx={half} ry="1.4" opacity={opacity} />)}
      </g>
    </g>
  )
}

/** The lighthouse, which stands with its foot at (600, 232). */
function Lighthouse() {
  return (
    <>
      <path d="M588.500 232L593 156H607L611.500 232Z" fill={ink('tower')} />
      <path d="M600 156H607L611.500 232H602Z" fill={ink('tower-shade')} />
      <path d="M591.700 178H608.300L609.500 198H590.500Z" fill={ink('band')} />
      <path d="M590 152.500H610V156H590Z" fill={ink('band')} />
      <path d="M594.500 138.500H605.500V152.500H594.500Z" fill={ink('glass')} />
      <path d="M592.500 139Q600 126 607.500 139Z" fill={ink('band')} />
      <path d="M600 124V132" stroke={ink('band')} strokeWidth="1.400" />
    </>
  )
}

type Fleet = { boats: number; running: number }

function RightShore({ boats, running }: Fleet) {
  return (
    <svg viewBox="0 0 900 520" className="cove-right">
      <Mirrored id="cove-right-land" width={900}>
        <path d="M0 260C110 256 190 240 290 232C400 222 470 206 580 200C690 192 790 170 900 150V260Z" fill={ink('far')} />
        <path d="M330 260C420 250 470 236 560 232C660 226 740 196 900 176V260Z" fill={ink('mid')} />
        <path d="M506 260C530 246 556 234 590 231C640 228 668 220 704 203C770 178 820 164 900 132V260Z" fill={ink('near')} />
        <path d={RIGHT_PINES} fill={ink('near')} />
        <Snow id="cove-right-snow" drifts={RIGHT_DRIFTS} ridges="M506 260C530 246 556 234 590 231C640 228 668 220 704 203C770 178 820 164 900 132" trees={RIGHT_TREES} shore="M506 259H900" />
        <Spring meadow="M506 260C560 244 620 250 690 243C760 238 830 250 900 244V260Z" flies={[[548, 240], [668, 248], [726, 232], [790, 246], [858, 228]]} />
        <path d="M630 228V214L643 205L656 214V226Z" fill={ink('house')} />
        <path d="M627 215L643 203L659 215L657 217L643 207L629 217Z" fill={ink('near')} />
        <Lighthouse />
      </Mirrored>
      <rect x="640" y="215" width="5.500" height="6" rx="0.800" fill={ink('lamp')} />
      <Summer />
      <LitLamp />
      {/* The farthest first, so that a nearer boat lies in front. */}
      {MOORINGS.slice(0, boats).map((mooring, i) => ({ ...mooring, lit: i < running })).sort((a, b) => a.at[1] - b.at[1]).map((boat) => (
        <Boat key={boat.at[0]} {...boat} />
      ))}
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

/** Drawn again only when the number of boats or of their lights changes. */
export const Cove = memo(function Cove({ boats, running }: Fleet) {
  return (
    <div aria-hidden="true" data-cove className="cove">
      <svg className="cove-stars">
        <pattern id="cove-sky" width="720" height="170" patternUnits="userSpaceOnUse">
          {STARS.map(([x, y, r]) => <circle key={x} cx={x} cy={y} r={r} fill={ink('star')} />)}
        </pattern>
        <rect width="100%" height="100%" fill="url(#cove-sky)" />
      </svg>
      <div className="cove-aurora cove-detail-iris" />
      <LeftShore />
      <RightShore boats={boats} running={running} />
      <svg className="cove-glints">
        <pattern id="cove-water" width="860" height="60" patternUnits="userSpaceOnUse">
          {GLINTS.map(([x, y, half]) => (
            <ellipse key={`${x} ${y}`} cx={x} cy={y} rx={half} ry={0.5 + y / 60} fill={ink('glint')} opacity={0.5 - y / 120} />
          ))}
        </pattern>
        <rect width="100%" height="60" fill="url(#cove-water)" />
      </svg>
      <div className="cove-fog cove-detail-lichen" />
    </div>
  )
})

/** A small part of the cove for the foot of the sidebar, which shows while the large one is hidden: one
 *  headland, the lighthouse and still water. Its lamp is lit as the large one's is. */
export function CoveFoot() {
  return (
    <div aria-hidden="true" data-cove-foot className="cove-foot">
      <div>
        <svg viewBox="442 112 316 172" preserveAspectRatio="xMidYMax slice">
          <path d="M440 260C480 244 540 250 590 231C640 228 690 212 760 188V260Z" fill={ink('near')} />
          <Lighthouse />
          <g className="cove-lit" fill="hsl(var(--signal))">
            <circle cx="600" cy="144.5" r="28" opacity="0.18" />
            <circle cx="600" cy="144.5" r="15" opacity="0.38" />
            <rect x="595.5" y="139.5" width="9" height="10.5" rx="1.5" />
            <ellipse cx="601" cy="266" rx="11" ry="1.4" opacity="0.6" />
            <ellipse cx="598" cy="274" rx="15" ry="1.4" opacity="0.35" />
          </g>
          <g fill={ink('glint')} opacity="0.45">
            <ellipse cx="520" cy="265" rx="20" ry="0.8" />
            <ellipse cx="566" cy="272" rx="13" ry="0.9" />
            <ellipse cx="636" cy="268" rx="18" ry="0.8" />
          </g>
        </svg>
      </div>
    </div>
  )
}
