// Autumn: broadleaf trees among the pines, leaves on the water and in the air, and low fog.
import './lichen.css'
import { byColour, chance, ellipse, HORIZON as H, leaf, many, pines } from '../geometry'
import type { SeasonArt } from '../season'
import { bush, reeds, tree, type Shades } from './trees'

const random = chance(3119)
const shades = (n: number): Shades => [`var(--art-leaf-${n}0)`, `var(--art-leaf-${n}1)`, `var(--art-leaf-${n}2)`]
const SHADES = [0, 1, 2, 3].map(shades)
const LEAVES = [0, 1, 2, 3, 4].map((n) => `var(--art-fallen-${n})`)

/** The woods on the far slopes: small round crowns with a pine now and then. */
function woods(count: number, from: number, to: number, base: (x: number) => number) {
  return many(count, (i) => {
    const x = random.between(from, to)
    const y = base(x) + random.between(0, 15)
    if (i % 5 === 0) return <path key={i} d={pines([[x, y, random.between(26, 40)]])} fill="var(--art-pine)" />
    const [dark, mid] = random.pick(SHADES)
    return (
      <g key={i}>
        <path d={ellipse(x, y - 11, 11, 11) + ellipse(x - 6, y - 7, 7) + ellipse(x + 7, y - 8, 7)} fill={dark} />
        <path d={ellipse(x - 2, y - 15, 8, 7) + ellipse(x + 4, y - 12, 5)} fill={mid} />
      </g>
    )
  })
}

const broad = (trees: number[][]) => trees.map(([x, y, h, k, full]) => tree(random, x, y, h, SHADES[k], 'var(--art-trunk)', full))
const bushes = (at: number[][]) => at.map(([x, k]) => bush(random, x, H + 2, random.between(11, 18), SHADES[k]))

const leaves = (from: number, to: number, count: number) =>
  byColour(count, LEAVES, random, () => {
    const y = H + 6 + Math.pow(random.next(), 1.3) * 140
    return leaf(random.between(from, to), y, random.between(0.55, 1.2) * (1 + (y - H) / 230), random.between(-40, 40))
  }).map(({ colour, d }) => <path key={colour} d={d} fill={colour} opacity="0.85" />)

const falling = (from: number, to: number, count: number) =>
  byColour(count, LEAVES, random, () => leaf(random.between(from, to), random.between(40, H - 20), random.between(0.9, 1.4), random.between(0, 180)))
    .map(({ colour, d }) => <path key={colour} d={d} fill={colour} opacity="0.9" />)

const fog = (id: string, banks: number[][]) => (
  <>
    <defs>
      <radialGradient id={id}>
        <stop offset="0" stopColor="var(--art-fog)" stopOpacity="0.72" />
        <stop offset="0.6" stopColor="var(--art-fog)" stopOpacity="0.4" />
        <stop offset="1" stopColor="var(--art-fog)" stopOpacity="0" />
      </radialGradient>
    </defs>
    <g fill={`url(#${id})`} style={{ opacity: 'var(--art-fog-strength)' }}>
      {banks.map(([cx, cy, rx, ry]) => <ellipse key={cx} cx={cx} cy={cy} rx={rx} ry={ry} />)}
    </g>
  </>
)

const art: SeasonArt = {
  left: {
    land: (
      <>
        {woods(34, 104, 494, (x) => H - 6 - Math.max(0, 434 - x) * 0.38)}
        <path d={pines([[212, H - 2, 70], [384, 230, 22], [330, 212, 38]])} fill="var(--art-pine)" />
        {broad([[160, H - 2, 82, 2], [254, H - 1, 70, 0], [344, H - 1, 58, 1], [434, H, 50, 3]])}
        {bushes([[118, 3], [300, 0], [394, 2]])}
      </>
    ),
    water: <>{leaves(104, 524, 80)}{fog('cove-fog-left', [[404, H - 22, 340, 13], [194, H + 50, 300, 14], [660, H + 22, 420, 15]])}{reeds(random, 126, H + 100, 18)}</>,
    air: falling(430, 760, 6),
  },
  right: {
    land: (
      <>
        {woods(26, 560, 900, (x) => H - 6 - Math.max(0, x - 600) * 0.32)}
        <path d={pines([[778, H - 6, 104], [882, H - 8, 92], [757, 181, 33], [818, 160, 52]])} fill="var(--art-pine)" />
        {broad([[830, H - 12, 160, 0, 1.5], [730, H - 5, 116, 2], [658, H - 14, 80, 1], [495, H - 2, 64, 3]])}
        {bushes([[560, 1], [705, 0], [610, 3]])}
      </>
    ),
    water: <>{leaves(440, 900, 90)}{fog('cove-fog-right', [[560, H - 52, 300, 13], [720, H + 4, 380, 20], [860, H + 58, 260, 13]])}{reeds(random, 874, H + 96, 24)}</>,
    air: falling(200, 860, 12),
  },
}

export default art
